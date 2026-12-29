package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// drainStream pumps the pending stream ticks so the background streamer
// finishes before the test tears down (chatTestServer restores BaseURL in
// cleanup — racing a live streamer trips the race detector).
func drainStream(a *App) {
	for i := 0; i < 40 && a.streaming; i++ {
		runCmd(a, msgCmd(a.waitForStream()()))
	}
}

// TestQueueFollowUpWhileStreaming covers the whole queue flow: typing while
// a reply streams still reaches the composer, enter queues the follow-up,
// and the queued message sends automatically once the reply completes.
func TestQueueFollowUpWhileStreaming(t *testing.T) {
	chatTestServer(t, []string{"part"}, nil)
	a := searchChatApp(t)

	a.input.SetValue("first")
	if cmd := a.sendMessage(); cmd == nil {
		t.Fatal("sendMessage returned nil cmd")
	}
	if !a.streaming {
		t.Fatal("expected to be streaming")
	}

	// typing flows into the composer while streaming
	a.handleChatKeys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("next")})
	if a.input.Value() != "next" {
		t.Fatalf("composer = %q, want %q (typing must work while streaming)", a.input.Value(), "next")
	}

	// enter queues instead of sending
	a.handleChatKeys(tea.KeyMsg{Type: tea.KeyEnter})
	if len(a.queue) != 1 || a.queue[0] != "next" {
		t.Fatalf("queue = %v, want [next]", a.queue)
	}
	if a.input.Value() != "" {
		t.Errorf("composer should be cleared after queuing, got %q", a.input.Value())
	}

	// the whole chain: drain stream 1 → finalize → flush queue → stream 2
	runCmd(a, msgCmd(a.waitForStream()()))

	if a.streaming {
		t.Fatal("second stream should have completed")
	}
	if len(a.queue) != 0 {
		t.Errorf("queue should be empty, got %v", a.queue)
	}

	var users []string
	for _, m := range a.messages {
		if m.Role == "user" {
			users = append(users, m.Content)
		}
	}
	if len(users) != 2 || users[0] != "first" || users[1] != "next" {
		t.Fatalf("expected [first next] user turns, got %v", users)
	}
}

// TestSlashCommandsNotQueuedWhileStreaming verifies enter with a slash
// command is swallowed while streaming (commands wait for the stream).
func TestSlashCommandsNotQueuedWhileStreaming(t *testing.T) {
	chatTestServer(t, []string{"part"}, nil)
	a := searchChatApp(t)

	a.input.SetValue("first")
	a.sendMessage()

	a.input.SetValue("/ps")
	a.handleChatKeys(tea.KeyMsg{Type: tea.KeyEnter})
	if len(a.queue) != 0 {
		t.Errorf("slash commands must not be queued, queue = %v", a.queue)
	}
	if a.input.Value() != "/ps" {
		t.Errorf("composer should keep the draft, got %q", a.input.Value())
	}

	drainStream(a)
}

// TestQueueSurvivesStop verifies that pressing esc keeps queued follow-ups
// (they are not auto-sent after a user-requested stop).
func TestQueueSurvivesStop(t *testing.T) {
	chatTestServer(t, []string{"part"}, nil)
	a := searchChatApp(t)

	a.input.SetValue("first")
	a.sendMessage()

	a.input.SetValue("next")
	a.handleChatKeys(tea.KeyMsg{Type: tea.KeyEnter})
	if len(a.queue) != 1 {
		t.Fatalf("queue = %v, want one entry", a.queue)
	}

	// esc stops generation
	a.handleChatKeys(tea.KeyMsg{Type: tea.KeyEsc})
	if a.streamStopping != true {
		t.Error("esc should mark the stream as stopping")
	}

	// drain the aborted stream; the queue must not flush
	runCmd(a, msgCmd(a.waitForStream()()))
	if a.streaming {
		t.Fatal("stream should be stopped")
	}
	if len(a.queue) != 1 {
		t.Errorf("queue should survive esc-stop, got %v", a.queue)
	}

	// the next manual send clears the way: queue drains after that reply
	a.input.SetValue("manual")
	a.sendMessage()
	runCmd(a, msgCmd(a.waitForStream()()))
	if len(a.queue) != 0 {
		t.Errorf("queue should drain after the next completed reply, got %v", a.queue)
	}
}

// TestQueueClearedOnNewChat verifies /clear drops queued follow-ups.
func TestQueueClearedOnNewChat(t *testing.T) {
	a := newTestApp(t)
	a.queue = []string{"a", "b"}
	a.newChat()
	if len(a.queue) != 0 {
		t.Errorf("newChat should clear the queue, got %v", a.queue)
	}
}

// TestQueueIndicatorShown verifies the status bar renders the queued count.
func TestQueueIndicatorShown(t *testing.T) {
	a := searchChatApp(t)
	a.queue = []string{"one"}
	bar := a.renderModeBar(CurrentTheme)
	if !strings.Contains(stripANSI(bar), "1 queued") {
		t.Errorf("status bar missing queue indicator: %q", stripANSI(bar))
	}
}
