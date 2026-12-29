package ui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// transcriptSearchApp builds an app with a known transcript: some tall
// filler so the content overflows the viewport, then the word "sort" in an
// assistant reply (with styling around it) and in a tool result.
func transcriptSearchApp(t *testing.T) *App {
	t.Helper()
	a := searchChatApp(t)
	filler := make([]string, 40)
	for i := range filler {
		filler[i] = "filler line " + itoa(i)
	}
	a.messages = []ChatMessage{
		{Role: "assistant", Content: strings.Join(filler, "\n"), Time: time.Now()},
		{Role: "user", Content: "how do I sort a map?", Time: time.Now()},
		{Role: "assistant", Content: "Maps are unordered; collect keys and **sort** them.", Time: time.Now()},
		{Role: "system", Content: "note", Time: time.Now()},
		{Role: "tool", Name: "read_file", Content: "// sort.go\nfunc sortKeys()", Time: time.Now()},
	}
	a.showWelcome = false
	a.refreshChatView()
	return a
}

func ctrlF() tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyCtrlF}
}

func TestTranscriptSearchFindsMatchesAndJumps(t *testing.T) {
	a := transcriptSearchApp(t)
	prevY := a.chatView.YOffset

	a.handleChatKeys(ctrlF())
	if !a.transcriptSearch {
		t.Fatal("ctrl+f should open the search overlay")
	}

	// typing filters live
	for _, r := range "sort" {
		a.handleChatKeys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(string(r))})
	}
	if len(a.transcriptMatches) < 3 {
		t.Fatalf("expected several matches, got %d (%q)", len(a.transcriptMatches), a.transcriptQuery)
	}

	// the first selection jumps the viewport (away from the bottom)
	if a.chatView.YOffset == prevY {
		t.Error("selection should scroll the viewport to the match")
	}
	// the match is highlighted in place (reverse-video marker in the window)
	if !strings.Contains(a.chatView.View(), "\x1b[7m") {
		t.Error("viewport missing the in-place highlight")
	}

	// ↓ moves to the next match and re-applies the highlight
	a.handleChatKeys(tea.KeyMsg{Type: tea.KeyDown})
	if a.transcriptCursor != 1 {
		t.Errorf("cursor = %d, want 1", a.transcriptCursor)
	}

	// enter commits: overlay closes, position stays and the term stays
	// highlighted in the transcript
	y := a.chatView.YOffset
	a.handleChatKeys(tea.KeyMsg{Type: tea.KeyEnter})
	if a.transcriptSearch {
		t.Error("enter should close the overlay")
	}
	if !strings.Contains(a.chatView.View(), "\x1b[7m") {
		t.Error("the highlight should stay visible after enter")
	}
	if a.chatView.YOffset != y {
		t.Errorf("enter should keep the jump position: %d → %d", y, a.chatView.YOffset)
	}

	// the next content refresh clears the stale highlight
	a.addSystemMessage("note")
	if strings.Contains(a.chatView.View(), "\x1b[7m") {
		t.Error("a content refresh should clear the highlight")
	}
}

func TestTranscriptSearchEscRestoresScroll(t *testing.T) {
	a := transcriptSearchApp(t)
	prevY := a.chatView.YOffset

	a.handleChatKeys(ctrlF())
	for _, r := range "map" {
		a.handleChatKeys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(string(r))})
	}
	if len(a.transcriptMatches) == 0 {
		t.Fatal("expected matches for 'map'")
	}
	if a.chatView.YOffset == prevY && a.transcriptMatches[0].line > a.chatView.Height {
		t.Error("expected the viewport to jump to the match")
	}

	// esc restores the pre-search scroll position
	a.handleChatKeys(tea.KeyMsg{Type: tea.KeyEsc})
	if a.transcriptSearch {
		t.Error("esc should close the overlay")
	}
	if a.chatView.YOffset != prevY {
		t.Errorf("esc should restore the scroll position: got %d, want %d", a.chatView.YOffset, prevY)
	}
	if strings.Contains(a.chatView.View(), "\x1b[7m") {
		t.Error("esc should clear the in-place highlight")
	}
}

func TestTranscriptSearchNoMatchesAndEmptyQuery(t *testing.T) {
	a := transcriptSearchApp(t)

	a.handleChatKeys(ctrlF())
	// empty query shows the prompt, not matches
	a.handleChatKeys(tea.KeyMsg{Type: tea.KeyEnter})
	if a.transcriptSearch {
		t.Fatal("enter should close even with an empty query")
	}

	a.handleChatKeys(ctrlF())
	for _, r := range "zzzz" {
		a.handleChatKeys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(string(r))})
	}
	if len(a.transcriptMatches) != 0 {
		t.Fatalf("expected no matches, got %d", len(a.transcriptMatches))
	}
	// backspace edits the query and re-filters
	for range "zzzz" {
		a.handleChatKeys(tea.KeyMsg{Type: tea.KeyBackspace})
	}
	if a.transcriptQuery != "" {
		t.Fatalf("query should be empty, got %q", a.transcriptQuery)
	}
	a.handleChatKeys(tea.KeyMsg{Type: tea.KeyEsc})
	if a.transcriptSearch {
		t.Error("esc should close the overlay")
	}
}

func TestTranscriptSearchWrappedInRenderChat(t *testing.T) {
	a := transcriptSearchApp(t)
	a.handleChatKeys(ctrlF())
	for _, r := range "sort" {
		a.handleChatKeys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(string(r))})
	}
	view := a.View()
	if !strings.Contains(view, "Search chat") {
		t.Error("expected the search overlay over the chat")
	}
	if !strings.Contains(view, "matches") {
		t.Error("expected the match counter")
	}
	// the overlay lists snippets with the inverted term
	if !strings.Contains(view, "\x1b[7m") {
		t.Error("match rows should highlight the term")
	}
}

func TestTranscriptSearchBlockedWhileStreaming(t *testing.T) {
	chatTestServer(t, []string{"x"}, nil)
	a := transcriptSearchApp(t)
	a.input.SetValue("hi")
	a.sendMessage()

	a.handleChatKeys(ctrlF())
	if a.transcriptSearch {
		t.Error("search must not open while a reply streams (moving target)")
	}
	drainStream(a)
}

// TestReverseVisibleRange covers the ANSI-aware highlight: offsets count
// visible bytes only, and a style reset inside the match re-emits reverse
// video.
func TestReverseVisibleRange(t *testing.T) {
	styled := "\x1b[31mred\x1b[0m plain"
	// match "d pl" — spans the reset boundary
	got := reverseVisibleRange(styled, 2, 6)
	if !strings.Contains(got, "\x1b[7md\x1b[0m\x1b[7m pl") {
		t.Errorf("reverse should survive the mid-match reset, got %q", got)
	}
	if !strings.HasSuffix(got, "\x1b[27main") {
		t.Errorf("reverse should end after the match, got %q", got)
	}

	// match entirely inside a styled run
	got = reverseVisibleRange("\x1b[31mred\x1b[0m", 0, 3)
	if !strings.HasPrefix(got, "\x1b[31m\x1b[7mr") {
		t.Errorf("reverse should start at the first visible byte, got %q", got)
	}

	// empty/invalid ranges are a no-op
	if got := reverseVisibleRange("plain", 3, 3); got != "plain" {
		t.Errorf("empty range should be a no-op, got %q", got)
	}
}

func TestMatchSnippetInvertsTerm(t *testing.T) {
	snip := matchSnippet("the quick brown fox", 4, 9, 44)
	if !strings.Contains(snip, "\x1b[7mquick\x1b[27m") {
		t.Errorf("snippet should invert the term, got %q", snip)
	}
	// long matches clip to the window
	snip = matchSnippet(strings.Repeat("a", 300), 10, 290, 44)
	if len(snip) > 60 {
		t.Errorf("clipped snippet too long: %d", len(snip))
	}
}
