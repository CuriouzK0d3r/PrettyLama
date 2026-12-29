package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// TestPlainArrowKeysRecallPromptHistory covers the terminal-style ↑/↓ binding:
// plain arrows walk previously sent prompts while the composer is active.
func TestPlainArrowKeysRecallPrompt(t *testing.T) {
	a := newTestApp(t)
	a.state = stateChatting
	a.pushHistory("first prompt")
	a.pushHistory("second prompt")

	// ↑ on an empty composer recalls the most recent prompt.
	a.handleChatKeys(tea.KeyMsg{Type: tea.KeyUp})
	if got := a.input.Value(); got != "second prompt" {
		t.Fatalf("↑ on empty input = %q, want %q", got, "second prompt")
	}
	if a.historyPos != len(a.history)-1 {
		t.Fatalf("historyPos = %d, want %d", a.historyPos, len(a.history)-1)
	}

	// Repeated ↑ walks to older entries.
	a.handleChatKeys(tea.KeyMsg{Type: tea.KeyUp})
	if got := a.input.Value(); got != "first prompt" {
		t.Fatalf("second ↑ = %q, want %q", got, "first prompt")
	}

	// The in-progress draft is stashed on the first ↑ and restored by ↓
	// past the newest entry.
	a.input.SetValue("draft in progress")
	a.historyPos = -1
	a.handleChatKeys(tea.KeyMsg{Type: tea.KeyUp})
	if got := a.input.Value(); got != "second prompt" {
		t.Fatalf("↑ with draft = %q, want %q", got, "second prompt")
	}
	a.handleChatKeys(tea.KeyMsg{Type: tea.KeyDown})
	a.handleChatKeys(tea.KeyMsg{Type: tea.KeyDown})
	if got := a.input.Value(); got != "draft in progress" {
		t.Fatalf("↓ past newest = %q, want restored draft %q", got, "draft in progress")
	}
	if a.historyPos != -1 {
		t.Fatalf("historyPos = %d, want -1 after restoring draft", a.historyPos)
	}
}

// TestTypingExitsHistoryBrowsing checks that any other keypress re-anchors
// history browsing at the live draft.
func TestTypingExitsHistoryBrowsing(t *testing.T) {
	a := newTestApp(t)
	a.state = stateChatting
	a.pushHistory("earlier prompt")

	a.handleChatKeys(tea.KeyMsg{Type: tea.KeyUp})
	if a.historyPos == -1 {
		t.Fatal("↑ did not start history browsing")
	}
	a.handleChatKeys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	if a.historyPos != -1 {
		t.Fatalf("historyPos = %d after typing, want -1", a.historyPos)
	}
}

// TestArrowKeysNoHistoryRecallWhileStreaming checks that ↑ does not recall
// history while a response streams (the composer is frozen then; the existing
// TestArrowKeysScrollWhileStreaming covers the scroll role).
func TestArrowKeysNoHistoryRecallWhileStreaming(t *testing.T) {
	a := newTestApp(t)
	a.state = stateChatting
	a.pushHistory("sent prompt")
	a.streaming = true

	a.handleChatKeys(tea.KeyMsg{Type: tea.KeyUp})
	if got := a.input.Value(); got != "" {
		t.Fatalf("↑ while streaming recalled %q, want no recall", got)
	}
	if a.historyPos != -1 {
		t.Fatalf("historyPos = %d while streaming, want -1", a.historyPos)
	}
}

// TestCtrlArrowsStillRecallHistory preserves the original ctrl+up/ctrl+down
// bindings alongside the new plain-arrow ones.
func TestCtrlArrowsStillRecallHistory(t *testing.T) {
	a := newTestApp(t)
	a.state = stateChatting
	a.pushHistory("sent prompt")

	a.handleChatKeys(tea.KeyMsg{Type: tea.KeyCtrlUp})
	if got := a.input.Value(); got != "sent prompt" {
		t.Fatalf("ctrl+up = %q, want %q", got, "sent prompt")
	}
	a.handleChatKeys(tea.KeyMsg{Type: tea.KeyCtrlDown})
	if a.historyPos != -1 {
		t.Fatalf("historyPos = %d after ctrl+down, want -1", a.historyPos)
	}
}
