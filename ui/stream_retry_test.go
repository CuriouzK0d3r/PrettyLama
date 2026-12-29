package ui

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"
)

// TestStreamRetryResumesReply verifies that a dropped connection is
// retried: the partial reply rides along as the last assistant message,
// the resumed tokens accumulate into the same bubble, and the finished
// transcript holds one complete message.
func TestStreamRetryResumesReply(t *testing.T) {
	a := searchChatApp(t)

	var calls int32
	a.streamer = func(ctx context.Context, model string, messages []ollama.Message, noThink bool, tools []ollama.Tool, ch chan<- ollama.StreamEvent, opts ...ollama.Option) {
		defer close(ch)
		if atomic.AddInt32(&calls, 1) == 1 {
			ch <- ollama.StreamEvent{Content: "partial"}
			ch <- ollama.StreamEvent{Error: ollama.ErrStreamIncomplete}
			return
		}
		// the resume must carry the partial as the assistant tail
		last := messages[len(messages)-1]
		if last.Role != "assistant" || last.Content != "partial" {
			t.Errorf("resume payload should end with the partial assistant turn, got role=%q content=%q", last.Role, last.Content)
		}
		ch <- ollama.StreamEvent{Content: " done"}
	}

	a.input.SetValue("hi")
	if cmd := a.sendMessage(); cmd == nil {
		t.Fatal("sendMessage returned nil cmd")
	}
	// error tick → retry → resumed stream → done → finalize, one chain
	runCmd(a, msgCmd(a.waitForStream()()))

	if calls != 2 {
		t.Fatalf("expected 2 streamer calls (drop + resume), got %d", calls)
	}
	if a.streaming {
		t.Error("stream should be complete")
	}
	if a.streamErr != nil {
		t.Errorf("streamErr should stay nil after a successful resume, got %v", a.streamErr)
	}
	if len(a.messages) == 0 {
		t.Fatal("no messages recorded")
	}
	last := a.messages[len(a.messages)-1]
	if last.Role != "assistant" || last.Content != "partial done" {
		t.Errorf("final reply = %q, want %q", last.Content, "partial done")
	}
	// the retry notice is part of the transcript
	found := false
	for _, m := range a.messages {
		if m.Role == "system" && strings.Contains(m.Content, "resuming the reply") {
			found = true
		}
	}
	if !found {
		t.Error("transcript missing the resume notice")
	}
}

// TestStreamRetryCapStopsAfterMax verifies that repeated failures give up
// after maxStreamRetries, keeping the partial reply and surfacing the error.
func TestStreamRetryCapStopsAfterMax(t *testing.T) {
	a := searchChatApp(t)

	var calls int32
	a.streamer = func(ctx context.Context, model string, messages []ollama.Message, noThink bool, tools []ollama.Tool, ch chan<- ollama.StreamEvent, opts ...ollama.Option) {
		defer close(ch)
		if atomic.AddInt32(&calls, 1) == 1 {
			ch <- ollama.StreamEvent{Content: "bit"}
		}
		ch <- ollama.StreamEvent{Error: errors.New("boom")}
	}

	a.input.SetValue("hi")
	a.sendMessage()
	runCmd(a, msgCmd(a.waitForStream()()))

	if want := int32(1 + maxStreamRetries); calls != want {
		t.Fatalf("expected %d streamer calls (initial + retries), got %d", want, calls)
	}
	if a.streaming {
		t.Error("stream should be failed and done")
	}
	if a.streamErr == nil {
		t.Error("final failure should surface the stream error")
	}
	// the partial content from the first attempt is kept
	last := a.messages[len(a.messages)-1]
	if last.Role != "assistant" || last.Content != "bit" {
		t.Errorf("partial reply = %+v, want content %q", last, "bit")
	}
}

// TestStreamStopSkipsRetry verifies that an esc-pressed stop wins over the
// automatic retry, so a user cancel is never fought with a new stream.
func TestStreamStopSkipsRetry(t *testing.T) {
	a := searchChatApp(t)

	var calls int32
	a.streamer = func(ctx context.Context, model string, messages []ollama.Message, noThink bool, tools []ollama.Tool, ch chan<- ollama.StreamEvent, opts ...ollama.Option) {
		defer close(ch)
		atomic.AddInt32(&calls, 1)
		ch <- ollama.StreamEvent{Error: errors.New("boom")}
	}

	a.input.SetValue("hi")
	a.sendMessage()
	// simulate the race: the user pressed esc just before the error lands
	a.stopStream()

	runCmd(a, msgCmd(a.waitForStream()()))
	if calls != 1 {
		t.Fatalf("esc-stop must not be retried, got %d streamer calls", calls)
	}
	if a.streamErr == nil {
		t.Error("the original error should surface")
	}
	if a.streaming {
		t.Error("stream should be over")
	}
}

// TestCompactionNeverRetries verifies a failed compact stream falls back to
// the clean "transcript unchanged" path instead of resuming.
func TestCompactionNeverRetries(t *testing.T) {
	a := searchChatApp(t)
	big := strings.Repeat("x", autoCompactTokenThreshold*4+1000)
	a.messages = []ChatMessage{
		{Role: "user", Content: big},
		{Role: "assistant", Content: "long reply"},
		{Role: "user", Content: "second question"},
		{Role: "assistant", Content: "another reply"},
		{Role: "user", Content: "new question"},
	}

	var calls int32
	a.streamer = func(ctx context.Context, model string, messages []ollama.Message, noThink bool, tools []ollama.Tool, ch chan<- ollama.StreamEvent, opts ...ollama.Option) {
		defer close(ch)
		atomic.AddInt32(&calls, 1)
		ch <- ollama.StreamEvent{Error: errors.New("boom")}
	}

	cmd := a.maybeAutoCompact()
	if cmd == nil {
		t.Fatal("auto-compact should trigger")
	}
	runCmd(a, cmd)

	if calls != 1 {
		t.Fatalf("compaction must not be retried, got %d streamer calls", calls)
	}
	if a.compacting {
		t.Error("compacting flag should be cleared after the failure")
	}
	// the compact failure path reports the transcript is unchanged
	found := false
	for _, m := range a.messages {
		if m.Role == "system" && strings.Contains(m.Content, "Compact failed") {
			found = true
		}
	}
	if !found {
		t.Error("missing compact-failure notice")
	}
}

// TestAutoCompactResumesOriginalReply verifies the full chain: a send that
// triggers auto-compact still gets its reply once the summary lands (the
// compact stream runs between the user message and its answer).
func TestAutoCompactResumesOriginalReply(t *testing.T) {
	var chatReq map[string]any
	chatTestServer(t, []string{"compressed", "context"}, &chatReq)

	a := searchChatApp(t)
	big := strings.Repeat("x", autoCompactTokenThreshold*4+1000)
	a.messages = []ChatMessage{
		{Role: "user", Content: big},
		{Role: "assistant", Content: "long reply"},
		{Role: "user", Content: "second question"},
		{Role: "assistant", Content: "another reply"},
	}

	a.input.SetValue("new question")
	cmd := a.sendMessage()
	if cmd == nil {
		t.Fatal("sendMessage returned nil")
	}
	// compact stream → summary swap → resumed original stream → finalize,
	// all in one command chain
	runCmd(a, cmd)

	if a.streaming {
		t.Fatal("stream should have completed")
	}
	if a.compacting {
		t.Error("compacting flag should be cleared")
	}
	// the span was replaced by the compact bubble
	if !strings.Contains(a.messages[0].Content, compactPrefix) {
		t.Errorf("expected the compact bubble first, got %q", a.messages[0].Content)
	}
	// the triggering message kept its place after the compact bubble…
	var sawNewQuestion bool
	for _, m := range a.messages {
		if m.Content == "new question" {
			sawNewQuestion = true
		}
	}
	if !sawNewQuestion {
		t.Error("the triggering user message disappeared")
	}
	// …and received a real reply (not the compact bubble)
	last := a.messages[len(a.messages)-1]
	if last.Role != "assistant" || strings.HasPrefix(last.Content, compactPrefix) {
		t.Errorf("last message should be the resumed reply, got %+v", last)
	}
	if last.Content == "" {
		t.Error("resumed reply is empty")
	}
}
