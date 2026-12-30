package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/CuriouzK0d3r/PrettyLama/internal/testhome"
	"github.com/CuriouzK0d3r/PrettyLama/ollama"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func newTestApp(t *testing.T) *App {
	t.Helper()
	// Isolate storage (history/config) from the real user home directory so
	// tests never read or write ~/.prettylama.
	testhome.Set(t, t.TempDir())
	a := NewApp()
	a.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	return a
}

func TestViewSmokeAllScreens(t *testing.T) {
	a := newTestApp(t)

	if a.View() == "" {
		t.Fatal("empty loading view")
	}

	a.models = []ollama.Model{
		{Name: "llama3.2:latest", Size: 2019393189},
		{Name: "deepseek-r1:14b", Size: 8988712314},
		{Name: "gpt-oss:cloud", Size: 0},
	}
	a.filterModels()
	a.state = stateModelPicker
	if a.View() == "" {
		t.Fatal("empty picker view")
	}

	a.cursor = 1
	if a.View() == "" {
		t.Fatal("empty picker view with selection")
	}

	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.messages = []ChatMessage{
		{Role: "user", Content: "hello **world** with `code`", Time: time.Now()},
		{Role: "assistant", Content: "# Title\n\nsome text\n- item one\n- item two\n\n```go\nfmt.Println(\"hi\")\n```\n> a quote\n1. first\n2. second\n---\nthe end", Time: time.Now()},
		{Role: "system", Content: "system prompt set", Time: time.Now()},
	}
	a.showWelcome = false
	a.refreshChatView()
	if a.View() == "" {
		t.Fatal("empty chat view")
	}

	a.streaming = true
	a.streamingRaw.WriteString("partial response text")
	a.refreshChatView()
	if a.View() == "" {
		t.Fatal("empty streaming view")
	}

	a.streaming = false
	a.showHelp = true
	a.refreshChatView()
	if a.View() == "" {
		t.Fatal("empty help view")
	}
	a.showHelp = false

	a.state = stateSaving
	if a.View() == "" {
		t.Fatal("empty saving view")
	}

	a.state = stateError
	a.errorMsg = "ollama is not running"
	if a.View() == "" {
		t.Fatal("empty error view")
	}
}

func TestViewSmokeAllThemes(t *testing.T) {
	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.messages = []ChatMessage{
		{Role: "user", Content: "hello there", Time: time.Now()},
		{Role: "assistant", Content: "hi! **welcome**\n```go\nx := 1\n```", Time: time.Now()},
	}
	a.showWelcome = false
	a.refreshChatView()

	for i := range Themes {
		SetTheme(i)
		if a.View() == "" {
			t.Fatalf("empty chat view for theme %s", Themes[i].Name)
		}
	}
	SetTheme(0)
}

func TestViewSmokeNarrowTerminal(t *testing.T) {
	a := NewApp()
	a.Update(tea.WindowSizeMsg{Width: 44, Height: 14})

	a.models = []ollama.Model{{Name: "llama3.2:latest", Size: 2019393189}}
	a.filterModels()
	a.state = stateModelPicker
	if a.View() == "" {
		t.Fatal("empty narrow picker view")
	}

	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.messages = []ChatMessage{
		{Role: "user", Content: "a somewhat longer message that should wrap nicely even on a narrow terminal", Time: time.Now()},
		{Role: "assistant", Content: "and a longer assistant reply with markdown\n\n- one\n- two\n\n```python\nprint('hello')\n```", Time: time.Now()},
	}
	a.showWelcome = false
	a.refreshChatView()
	if a.View() == "" {
		t.Fatal("empty narrow chat view")
	}
}

func chatAppWithLongHistory(t *testing.T) *App {
	t.Helper()
	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.showWelcome = false
	for i := 0; i < 12; i++ {
		a.messages = append(a.messages,
			ChatMessage{Role: "user", Content: "question number " + time.Now().Format("15:04:05"), Time: time.Now()},
			ChatMessage{Role: "assistant", Content: "answer with some longer text\n\n- point one\n- point two\n\n```go\nfmt.Println(\"line\")\n```\nmore filler text to make this tall", Time: time.Now()},
		)
	}
	a.refreshChatView()
	a.chatView.GotoBottom()
	return a
}

func wheelMsg(up bool) tea.MouseMsg {
	btn := tea.MouseButtonWheelDown
	if up {
		btn = tea.MouseButtonWheelUp
	}
	return tea.MouseMsg{Action: tea.MouseActionPress, Button: btn, X: 10, Y: 10}
}

func TestMouseWheelScrollsChat(t *testing.T) {
	a := chatAppWithLongHistory(t)
	if !a.chatView.AtBottom() {
		t.Fatal("expected to start at bottom")
	}

	a.Update(wheelMsg(true))
	if a.chatView.AtBottom() {
		t.Error("wheel up did not scroll up")
	}

	y := a.chatView.YOffset
	a.Update(wheelMsg(false))
	if a.chatView.YOffset <= y {
		t.Error("wheel down did not scroll down")
	}
}

func TestMouseWheelScrollsWhileStreaming(t *testing.T) {
	a := chatAppWithLongHistory(t)
	a.streaming = true
	a.streamingRaw.WriteString("partial")

	a.Update(wheelMsg(true))
	if a.chatView.AtBottom() {
		t.Error("wheel up blocked during streaming")
	}
}

func TestArrowKeysScrollWhileStreaming(t *testing.T) {
	a := chatAppWithLongHistory(t)
	a.streaming = true

	a.Update(tea.KeyMsg{Type: tea.KeyUp})
	if a.chatView.AtBottom() {
		t.Error("up key blocked during streaming")
	}
}

func TestMouseWheelMovesPickerCursor(t *testing.T) {
	a := newTestApp(t)
	a.models = []ollama.Model{
		{Name: "llama3.2:latest", Size: 2019393189},
		{Name: "mistral:7b", Size: 4109865608},
		{Name: "gemma:7b", Size: 5045316242},
	}
	a.filterModels()
	a.state = stateModelPicker

	a.Update(wheelMsg(false))
	if a.cursor != 1 {
		t.Errorf("wheel down did not move cursor: %d", a.cursor)
	}
	a.Update(wheelMsg(true))
	if a.cursor != 0 {
		t.Errorf("wheel up did not move cursor: %d", a.cursor)
	}

	a.Update(wheelMsg(true))
	if a.cursor != 0 {
		t.Errorf("wheel up at top should clamp: %d", a.cursor)
	}
}

func TestRefreshKeepsScrollPositionWhenNotAtBottom(t *testing.T) {
	a := chatAppWithLongHistory(t)

	a.Update(wheelMsg(true))
	a.Update(wheelMsg(true))
	y := a.chatView.YOffset
	if a.chatView.AtBottom() {
		t.Fatal("expected to be scrolled up")
	}

	a.messages = append(a.messages, ChatMessage{
		Role: "assistant", Content: "a new streamed message that is long enough to change content height with several extra lines of text appended over time", Time: time.Now(),
	})
	a.refreshChatView()

	if a.chatView.YOffset != y {
		t.Errorf("refresh yanked scroll position: %d -> %d", y, a.chatView.YOffset)
	}
}

func TestRefreshSticksToBottom(t *testing.T) {
	a := chatAppWithLongHistory(t)
	if !a.chatView.AtBottom() {
		t.Fatal("expected to start at bottom")
	}

	a.messages = append(a.messages, ChatMessage{
		Role: "assistant", Content: "a newer message that is long enough to change content height with several extra lines of text appended over time", Time: time.Now(),
	})
	a.refreshChatView()

	if !a.chatView.AtBottom() {
		t.Error("refresh did not stick to bottom")
	}
}

func TestShimmerPreservesText(t *testing.T) {
	out := stripANSI(shimmerText(Ocean, "Thinking", 0))
	if out != "Thinking" {
		t.Errorf("shimmer mangled text: %q", out)
	}
}

func TestShimmerAnimates(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })

	a := shimmerText(Ocean, "Thinking", 0)
	b := shimmerText(Ocean, "Thinking", 4)
	if a == b {
		t.Error("shimmer output is static across frames")
	}
	if stripANSI(a) != "Thinking" || stripANSI(b) != "Thinking" {
		t.Error("shimmer changed visible text")
	}
}

func TestThinkingPhaseShowsPhrase(t *testing.T) {
	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.streaming = true
	a.mascotFrame = 0

	out := stripANSI(a.renderStreamingMessage())
	if !containsAny(out, thinkingPhrases) {
		t.Errorf("thinking phase missing phrase: %q", out)
	}

	a.mascotFrame = 120 // 3 phrase cycles later
	out = stripANSI(a.renderStreamingMessage())
	if !containsAny(out, thinkingPhrases) {
		t.Errorf("thinking phase missing cycled phrase: %q", out)
	}
}

func TestStreamingTextPhaseShowsRaw(t *testing.T) {
	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.streaming = true
	a.streamingRaw.WriteString("here is the answer text")

	out := stripANSI(a.renderStreamingMessage())
	if !strings.Contains(out, "here is the answer text") {
		t.Errorf("streaming text missing raw content: %q", out)
	}
}

func containsAny(s string, candidates []string) bool {
	for _, c := range candidates {
		if strings.Contains(s, c) {
			return true
		}
	}
	return false
}
