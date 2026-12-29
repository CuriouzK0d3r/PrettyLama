package ui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"
	"github.com/CuriouzK0d3r/PrettyLama/storage"
)

func storageHistoryFixture() *storage.History {
	return &storage.History{
		Sessions: []storage.Session{
			{ID: "a", Model: "llama3.2", Messages: []ollama.Message{{Role: "user", Content: "hi"}}},
			{ID: "b", Model: "llama3.2", Messages: []ollama.Message{{Role: "user", Content: "hey"}}},
			{ID: "c", Model: "llama3.2", Messages: []ollama.Message{{Role: "user", Content: "yo"}}},
		},
	}
}

func TestCommandHistoryNavigation(t *testing.T) {
	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting

	a.pushHistory("first question")
	a.pushHistory("second question")

	a.historyPrev()
	if a.input.Value() != "second question" {
		t.Errorf("historyPrev: got %q, want %q", a.input.Value(), "second question")
	}
	a.historyPrev()
	if a.input.Value() != "first question" {
		t.Errorf("historyPrev (2nd): got %q, want %q", a.input.Value(), "first question")
	}
	a.historyNext()
	if a.input.Value() != "second question" {
		t.Errorf("historyNext: got %q, want %q", a.input.Value(), "second question")
	}
	a.historyNext()
	if a.input.Value() != "" {
		t.Errorf("historyNext past end should restore draft, got %q", a.input.Value())
	}
}

func TestRegenerateResendsLastPrompt(t *testing.T) {
	var chatReq map[string]any
	chatTestServer(t, []string{"answer"}, &chatReq)

	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.showWelcome = false
	a.messages = []ChatMessage{
		{Role: "user", Content: "what is go?", Time: time.Now()},
		{Role: "assistant", Content: "go is a language", Time: time.Now()},
	}

	a.regenerate()
	for i := 0; i < 20 && a.streaming; i++ {
		a.Update(a.waitForStream()())
	}

	if a.streaming {
		t.Fatal("regenerate stream did not finish")
	}
	if len(a.messages) != 2 {
		t.Fatalf("expected 2 messages (user + fresh assistant), got %d", len(a.messages))
	}
	if a.messages[0].Role != "user" || a.messages[0].Content != "what is go?" {
		t.Errorf("user message changed: %+v", a.messages[0])
	}
	if a.messages[1].Role != "assistant" || a.messages[1].Content != "answer" {
		t.Errorf("expected regenerated assistant, got %+v", a.messages[1])
	}
}

func TestStopStreamCancelsContext(t *testing.T) {
	a := newTestApp(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.streamCancel = cancel

	a.stopStream()
	select {
	case <-ctx.Done():
	default:
		t.Fatal("stopStream did not cancel the stream context")
	}
	if a.streamCancel != nil {
		t.Error("stopStream should clear streamCancel")
	}
}

func TestThinkingStreamLifecycle(t *testing.T) {
	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.streaming = true

	a.Update(streamTickMsg{thinking: "step 1 "})
	a.Update(streamTickMsg{thinking: "step 2"})
	if a.thinkingRaw.String() != "step 1 step 2" {
		t.Fatalf("thinking = %q", a.thinkingRaw.String())
	}

	a.Update(streamTickMsg{content: "the answer"})
	a.Update(streamTickMsg{done: true})

	if a.streaming {
		t.Error("streaming should be false after done")
	}
	if a.thinkingRaw.Len() != 0 {
		t.Errorf("thinking should reset after finalize, got %q", a.thinkingRaw.String())
	}
	last := a.messages[len(a.messages)-1]
	if last.Role != "assistant" || last.Content != "the answer" {
		t.Errorf("bad final message: %+v", last)
	}
}

func TestSessionListNewestFirst(t *testing.T) {
	a := newTestApp(t)
	a.hist = storageHistoryFixture()
	list := a.sessionList()
	if len(list) != 3 {
		t.Fatalf("expected 3 sessions, got %d", len(list))
	}
	if list[0].ID != "c" || list[2].ID != "a" {
		t.Errorf("sessionList not newest-first: %+v", list)
	}
}

func TestNoThinkCommandSetsRequestField(t *testing.T) {
	var chatReq map[string]any
	chatTestServer(t, []string{"ok"}, &chatReq)

	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting

	a.input.SetValue("/nothink")
	a.SlashCommand()
	if !a.noThink {
		t.Fatal("/nothink should set noThink")
	}

	a.input.SetValue("hello")
	a.sendMessage()
	for i := 0; i < 20 && a.streaming; i++ {
		a.Update(a.waitForStream()())
	}

	if chatReq["think"] != false {
		t.Errorf("expected think=false in request, got %v", chatReq["think"])
	}
}

func TestThinkCommandClearsNoThink(t *testing.T) {
	var chatReq map[string]any
	chatTestServer(t, []string{"ok"}, &chatReq)

	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.noThink = true

	a.input.SetValue("/think")
	a.SlashCommand()
	if a.noThink {
		t.Fatal("/think should clear noThink")
	}

	a.input.SetValue("hello")
	a.sendMessage()
	for i := 0; i < 20 && a.streaming; i++ {
		a.Update(a.waitForStream()())
	}

	if _, ok := chatReq["think"]; ok {
		t.Errorf("expected think field omitted when thinking enabled, got %v", chatReq["think"])
	}
}

func TestUsageStatsRecordedAndRendered(t *testing.T) {
	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.streaming = true

	a.Update(streamTickMsg{content: "the answer"})
	a.Update(streamTickMsg{done: true, stats: &ollama.Stats{
		EvalCount:     42,
		EvalDuration:  int64(1 * time.Second),
		TotalDuration: int64(2 * time.Second),
	}})

	if a.streaming {
		t.Fatal("stream should be finished")
	}
	last := a.messages[len(a.messages)-1]
	if last.Role != "assistant" || last.Content != "the answer" {
		t.Fatalf("bad final message: %+v", last)
	}
	if last.Stats == nil {
		t.Fatal("assistant message should carry stats")
	}
	if got := last.Stats.TokPerSec(); got != 42 {
		t.Errorf("TokPerSec() = %v, want 42", got)
	}

	bar := a.renderStatusBar(CurrentTheme)
	if !strings.Contains(bar, "42 tok/s") {
		t.Errorf("status bar missing tok/s: %q", stripANSI(bar))
	}
	if !strings.Contains(bar, "42 tok") {
		t.Errorf("status bar missing token count: %q", stripANSI(bar))
	}
}

func TestUsageStatsClearedOnNewReply(t *testing.T) {
	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.streaming = true

	a.Update(streamTickMsg{content: "first"})
	a.Update(streamTickMsg{done: true, stats: &ollama.Stats{
		EvalCount:    10,
		EvalDuration: int64(time.Second),
	}})

	// next reply with no stats: older segment must not resurface
	a.streaming = true
	a.Update(streamTickMsg{content: "second"})
	a.Update(streamTickMsg{done: true})

	last := a.messages[len(a.messages)-1]
	if last.Stats != nil {
		t.Errorf("new reply should not inherit stats: %+v", last.Stats)
	}
	if seg := a.statsSegment(CurrentTheme); seg != "" {
		t.Errorf("status segment should disappear without stats, got %q", stripANSI(seg))
	}
}

func TestCtxCommandPersistsAndSendsOptions(t *testing.T) {
	var chatReq map[string]any
	chatTestServer(t, []string{"ok"}, &chatReq)

	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting

	a.input.SetValue("/ctx 8192")
	a.SlashCommand()
	if a.numCtx != 8192 {
		t.Fatalf("numCtx = %d, want 8192", a.numCtx)
	}

	a.input.SetValue("/ctx keep 30")
	a.SlashCommand()
	if a.keepAlive != "30" {
		t.Fatalf("keepAlive = %q, want 30", a.keepAlive)
	}

	// persisted config round-trips
	cfg, err := storage.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.NumCtx != 8192 || cfg.KeepAlive != "30" {
		t.Errorf("config round-trip: num_ctx=%d keep_alive=%q", cfg.NumCtx, cfg.KeepAlive)
	}

	a.input.SetValue("hello")
	a.sendMessage()
	for i := 0; i < 20 && a.streaming; i++ {
		a.Update(a.waitForStream()())
	}

	opts, ok := chatReq["options"].(map[string]any)
	if !ok {
		t.Fatalf("request missing options map: %v", chatReq)
	}
	if opts["num_ctx"] != float64(8192) {
		t.Errorf("num_ctx = %v, want 8192", opts["num_ctx"])
	}
	// keep_alive "30" is parsed as a number by OptionFromConfig and sent as a
	// JSON number, which Ollama accepts alongside string durations.
	if ka, ok := chatReq["keep_alive"].(float64); !ok || ka != 30 {
		t.Errorf("keep_alive = %v (%T), want 30", chatReq["keep_alive"], chatReq["keep_alive"])
	}
}

func TestCompactReplacesSpanWithSummary(t *testing.T) {
	var chatReq map[string]any
	chatTestServer(t, []string{"user wants X; decided Y; paths /a/b"}, &chatReq)

	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.showWelcome = false
	a.messages = []ChatMessage{
		{Role: "user", Content: "q1", Time: time.Now()},
		{Role: "assistant", Content: "a1", Time: time.Now()},
		{Role: "user", Content: "q2", Time: time.Now()},
		{Role: "assistant", Content: "a2", Time: time.Now()},
		{Role: "user", Content: "q3", Time: time.Now()},
		{Role: "assistant", Content: "a3", Time: time.Now()},
		{Role: "user", Content: "q4", Time: time.Now()},
		{Role: "assistant", Content: "a4", Time: time.Now()},
	}

	a.input.SetValue("/compact 2")
	cmd := a.SlashCommand()
	if cmd != nil {
		t.Fatal("/compact preview should not start a stream yet")
	}
	if !a.compactArmed {
		t.Fatal("compact preview should be armed for confirmation")
	}
	// confirm with y: the summarization stream starts
	a.handleChatKeys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	if !a.compacting {
		t.Fatal("compacting flag should be set during the summary pass")
	}

	for i := 0; i < 20 && a.streaming; i++ {
		a.Update(a.waitForStream()())
	}

	if a.compacting || a.streaming {
		t.Fatal("compaction should be finished")
	}

	// transcript: system-free span replaced by summary + kept 2 turns
	// (4 user/assistant messages: q3,a3,q4,a4) + [compact context]
	var summaryFound bool
	kept := 0
	for _, m := range a.messages {
		if strings.HasPrefix(m.Content, compactPrefix) {
			summaryFound = true
			if m.Role != "assistant" {
				t.Errorf("summary bubble should be assistant-role, got %q", m.Role)
			}
		}
		if m.Role == "user" || m.Role == "assistant" {
			if !strings.HasPrefix(m.Content, compactPrefix) {
				kept++
			}
		}
	}
	if !summaryFound {
		t.Fatalf("missing [compact context] bubble: %+v", a.messages)
	}
	if kept != 4 {
		t.Errorf("expected 4 kept turns (last 2 pairs), got %d: %+v", kept, a.messages)
	}

	// ordering: buildAPIMessages must emit summary before kept turns
	api := a.buildAPIMessages()
	summaryIdx, q3Idx := -1, -1
	for i, m := range api {
		if strings.HasPrefix(m.Content, compactPrefix) && summaryIdx < 0 {
			summaryIdx = i
		}
		if m.Content == "q3" && q3Idx < 0 {
			q3Idx = i
		}
	}
	if summaryIdx < 0 || q3Idx < 0 {
		t.Fatalf("api messages missing summary or q3: %+v", api)
	}
	if summaryIdx >= q3Idx {
		t.Errorf("summary must come before kept turns: summary@%d q3@%d", summaryIdx, q3Idx)
	}
}

func TestCompactNothingToDo(t *testing.T) {
	a := newTestApp(t)
	a.state = stateChatting
	a.messages = []ChatMessage{
		{Role: "user", Content: "only question", Time: time.Now()},
		{Role: "assistant", Content: "only answer", Time: time.Now()},
	}

	a.input.SetValue("/compact 2")
	a.SlashCommand()

	found := false
	for _, m := range a.messages {
		if m.Role == "system" && strings.Contains(m.Content, "nothing to compact") {
			found = true
		}
	}
	if !found {
		t.Error("expected 'nothing to compact' notice")
	}
}

func TestCompactStatusAndToggle(t *testing.T) {
	a := newTestApp(t)
	a.state = stateChatting

	a.input.SetValue("/compact --status")
	a.SlashCommand()
	last := a.messages[len(a.messages)-1]
	if last.Role != "system" || !strings.Contains(last.Content, "Context estimate") {
		t.Errorf("--status should print estimate, got %+v", last)
	}

	a.input.SetValue("/compact --off")
	a.SlashCommand()
	if a.autoCompact {
		t.Error("--off should disable autoCompact")
	}
	cfg, err := storage.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AutoCompact == nil || *cfg.AutoCompact {
		t.Error("--off should persist auto_compact=false")
	}

	a.input.SetValue("/compact --on")
	a.SlashCommand()
	if !a.autoCompact {
		t.Error("--on should enable autoCompact")
	}
	cfg, _ = storage.LoadConfig()
	if cfg.AutoCompact == nil || !*cfg.AutoCompact {
		t.Error("--on should persist auto_compact=true")
	}

	a.input.SetValue("/compact")
	a.SlashCommand()
	found := false
	for _, m := range a.messages {
		if m.Role == "system" && strings.Contains(m.Content, "not a turn count") {
			found = true
		}
	}
	// bare /compact on an empty transcript should hit nothing-to-compact
	if !found {
		last = a.messages[len(a.messages)-1]
		if !strings.Contains(last.Content, "nothing to compact") {
			t.Errorf("compact with no turns should be a no-op, got %+v", last)
		}
	}
}

func TestCompactPreviewCancel(t *testing.T) {
	a := newTestApp(t)
	a.state = stateChatting
	a.showWelcome = false
	a.messages = []ChatMessage{
		{Role: "user", Content: "q1", Time: time.Now()},
		{Role: "assistant", Content: "a1", Time: time.Now()},
		{Role: "user", Content: "q2", Time: time.Now()},
		{Role: "assistant", Content: "a2", Time: time.Now()},
	}

	a.input.SetValue("/compact")
	a.SlashCommand()
	if !a.compactArmed {
		t.Fatal("bare /compact should arm the confirmation")
	}
	if a.compacting {
		t.Fatal("nothing may compact before confirmation")
	}
	if !strings.Contains(a.messages[len(a.messages)-1].Content, "y to compact") {
		t.Errorf("preview should explain the confirm keys, got %q", a.messages[len(a.messages)-1].Content)
	}

	// n cancels: transcript untouched, no summary bubble, no stream
	a.handleChatKeys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n")})
	if a.compactArmed {
		t.Error("n should disarm the confirmation")
	}
	if a.compacting {
		t.Error("n must not start a compaction")
	}
	for _, m := range a.messages {
		if strings.HasPrefix(m.Content, compactPrefix) {
			t.Error("canceled compaction must not produce a summary bubble")
		}
	}

	// esc cancels too
	a.input.SetValue("/compact")
	a.SlashCommand()
	if !a.compactArmed {
		t.Fatal("second /compact should re-arm")
	}
	a.handleChatKeys(tea.KeyMsg{Type: tea.KeyEsc})
	if a.compactArmed {
		t.Error("esc should disarm the confirmation")
	}
}

func TestAutoCompactFiresOnThreshold(t *testing.T) {
	var chatReq map[string]any
	chatTestServer(t, []string{"compressed context"}, &chatReq)

	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.showWelcome = false
	big := strings.Repeat("x", autoCompactTokenThreshold*4+1000)
	a.messages = []ChatMessage{
		{Role: "user", Content: big, Time: time.Now()},
		{Role: "assistant", Content: "long reply", Time: time.Now()},
		{Role: "user", Content: "new question", Time: time.Now()},
	}

	// sendMessage pastes the last message; simulate the send of "new question"
	a.input.SetValue("followup")
	a.messages = append(a.messages, ChatMessage{Role: "user", Content: "followup", Time: time.Now()})
	cmd := a.maybeAutoCompact()
	if cmd == nil {
		t.Fatal("auto-compact should trigger past the threshold")
	}
	if !a.compacting {
		t.Error("compacting flag should be set")
	}
	for i := 0; i < 20 && a.streaming; i++ {
		a.Update(a.waitForStream()())
	}
	if !strings.Contains(a.messages[0].Content, compactPrefix) {
		t.Errorf("expected compact bubble first, got %+v", a.messages[:2])
	}
}

func TestCtxKeepUnloadsAndForever(t *testing.T) {
	a := newTestApp(t)
	a.state = stateChatting

	a.input.SetValue("/ctx keep 0")
	a.SlashCommand()
	if a.keepAlive != "0" {
		t.Errorf("keep 0 → keepAlive %q, want \"0\"", a.keepAlive)
	}

	a.input.SetValue("/ctx keep -1")
	a.SlashCommand()
	if a.keepAlive != "-1" {
		t.Errorf("keep -1 → keepAlive %q, want \"-1\"", a.keepAlive)
	}

	a.input.SetValue("/ctx 0")
	a.SlashCommand()
	if a.numCtx != 0 {
		t.Errorf("/ctx 0 should unset num_ctx, got %d", a.numCtx)
	}

	a.input.SetValue("/ctx")
	a.SlashCommand()
	found := false
	for _, m := range a.messages {
		if m.Role == "system" && strings.Contains(m.Content, "num_ctx") {
			found = true
		}
	}
	if !found {
		t.Error("bare /ctx should print current values")
	}
}

func TestEditLastMessageRestoresInputAndAttachments(t *testing.T) {
	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.showWelcome = false
	atts := []ollama.Attachment{{Name: "notes.txt", Kind: "text", Text: "hello"}}
	a.messages = []ChatMessage{
		{Role: "user", Content: "first question", Time: time.Now()},
		{Role: "assistant", Content: "first answer", Time: time.Now()},
		{Role: "user", Content: "second question", Time: time.Now(), Attachments: atts},
		{Role: "assistant", Content: "second answer", Time: time.Now()},
		{Role: "tool", Content: "tool output", ToolCallID: "call_1", Name: "read_file", Time: time.Now()},
	}

	a.editLastMessage()

	// trailing assistant + tool rows gone; first exchange kept
	if len(a.messages) != 2 {
		t.Fatalf("expected 2 messages after edit, got %d: %+v", len(a.messages), a.messages)
	}
	last := a.messages[len(a.messages)-1]
	if last.Role != "assistant" || last.Content != "first answer" {
		t.Errorf("transcript should end with first answer, got %+v", last)
	}

	// composer repopulated with the user text
	if got := a.input.Value(); got != "second question" {
		t.Errorf("input = %q, want %q", got, "second question")
	}

	// attachments back in the tray
	if len(a.pending) != 1 || a.pending[0].Name != "notes.txt" {
		t.Errorf("pending = %+v, want the message's attachment", a.pending)
	}
}

func TestEditLastMessageGuardedWhileStreaming(t *testing.T) {
	a := newTestApp(t)
	a.state = stateChatting
	a.streaming = true
	a.messages = []ChatMessage{
		{Role: "user", Content: "q", Time: time.Now()},
		{Role: "assistant", Content: "a", Time: time.Now()},
	}

	if cmd := a.editLastMessage(); cmd != nil {
		t.Error("edit during streaming should be a no-op")
	}
	if len(a.messages) != 2 {
		t.Errorf("messages changed during streaming: %d", len(a.messages))
	}
}

func TestEditLastMessageEmptyTranscript(t *testing.T) {
	a := newTestApp(t)
	a.state = stateChatting
	a.messages = nil

	a.editLastMessage()
	if a.input.Value() != "" {
		t.Errorf("input should stay empty, got %q", a.input.Value())
	}
	found := false
	for _, m := range a.messages {
		if m.Role == "system" && strings.Contains(m.Content, "Nothing to edit") {
			found = true
		}
	}
	if !found {
		t.Error("expected 'Nothing to edit' system notice")
	}
}

func TestCtrlEInvokesEdit(t *testing.T) {
	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.messages = []ChatMessage{
		{Role: "user", Content: "typed earlier", Time: time.Now()},
		{Role: "assistant", Content: "reply", Time: time.Now()},
	}

	a.Update(tea.KeyMsg{Type: tea.KeyCtrlE})
	if a.input.Value() != "typed earlier" {
		t.Errorf("ctrl+e should load the message, got %q", a.input.Value())
	}
	if len(a.messages) != 0 {
		t.Errorf("messages should be truncated to before the user turn, got %d", len(a.messages))
	}
}

func TestStatusBarAlwaysShowsAgentState(t *testing.T) {
	a := newTestApp(t)

	a.agentMode = false
	if bar := a.renderStatusBar(CurrentTheme); !strings.Contains(stripANSI(bar), "agent ✗") {
		t.Errorf("status bar should show agent ✗ when disabled: %q", stripANSI(bar))
	}

	a.agentMode = true
	if bar := a.renderStatusBar(CurrentTheme); !strings.Contains(stripANSI(bar), "agent ✓") {
		t.Errorf("status bar should show agent ✓ when enabled: %q", stripANSI(bar))
	}
}
