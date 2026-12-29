package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"
	"github.com/CuriouzK0d3r/PrettyLama/storage"

	tea "github.com/charmbracelet/bubbletea"
)

func keyRunes(s string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

// saveOneSession stores a session through storage so the modal has data.
// The app must already exist: newTestApp isolates HOME, and storage resolves
// it lazily, so saving before the app would write to the real home.
func saveOneSession(t *testing.T, firstUser string) {
	t.Helper()
	msgs := []ollama.Message{
		{Role: "user", Content: firstUser},
		{Role: "assistant", Content: "answer"},
	}
	if err := storage.SaveSession("llama3.2", msgs, ""); err != nil {
		t.Fatal(err)
	}
}

func TestSessionsSearchFiltersByContent(t *testing.T) {
	a := searchChatApp(t)
	saveOneSession(t, "help me with go concurrency")
	saveOneSession(t, "python list comprehensions")
	a.hist, _ = storage.LoadHistory()

	// open the modal
	a.input.SetValue("/sessions")
	a.SlashCommand()
	if a.state != stateSessions {
		t.Fatal("expected the sessions modal")
	}
	if len(a.visibleSessions()) != 2 {
		t.Fatalf("visible sessions = %d, want 2", len(a.visibleSessions()))
	}

	// "/" starts the search, typing filters over title + content
	a.handleSessionKeys(keyRunes("/"))
	if !a.sessionSearch {
		t.Fatal("search mode should be on after /")
	}
	for _, r := range "python" {
		a.handleSessionKeys(keyRunes(string(r)))
	}

	got := a.visibleSessions()
	if len(got) != 1 {
		t.Fatalf("filtered sessions = %d, want 1: %v", len(got), got)
	}
	if !strings.Contains(got[0].Messages[0].Content, "python") {
		t.Errorf("wrong session matched: %+v", got[0])
	}

	// enter restores it and leaves search mode
	a.handleSessionKeys(tea.KeyMsg{Type: tea.KeyEnter})
	if a.state != stateChatting {
		t.Error("enter should restore the session and close the modal")
	}
	if a.sessionSearch {
		t.Error("search should reset on restore")
	}
}

func TestSessionsSearchBackspaceAndEsc(t *testing.T) {
	a := searchChatApp(t)
	saveOneSession(t, "go question one")
	saveOneSession(t, "go question two")
	a.hist, _ = storage.LoadHistory()
	a.state = stateSessions

	// type a query that matches nothing, backspace to match again
	a.handleSessionKeys(keyRunes("/"))
	for _, r := range "zzz" {
		a.handleSessionKeys(keyRunes(string(r)))
	}
	if len(a.visibleSessions()) != 0 {
		t.Fatalf("zzz should match nothing, got %d", len(a.visibleSessions()))
	}
	a.handleSessionKeys(tea.KeyMsg{Type: tea.KeyBackspace})
	a.handleSessionKeys(tea.KeyMsg{Type: tea.KeyBackspace})
	if a.sessionQuery != "z" {
		t.Errorf("query after backspace = %q, want %q", a.sessionQuery, "z")
	}
	if len(a.visibleSessions()) != 0 {
		t.Errorf("z should still match nothing, got %d", len(a.visibleSessions()))
	}
	a.handleSessionKeys(tea.KeyMsg{Type: tea.KeyBackspace})
	if a.sessionQuery != "" {
		t.Errorf("query should be empty, got %q", a.sessionQuery)
	}
	if len(a.visibleSessions()) != 2 {
		t.Errorf("empty query shows everything, got %d", len(a.visibleSessions()))
	}

	// esc with a query only clears the search
	a.handleSessionKeys(keyRunes("x"))
	a.handleSessionKeys(tea.KeyMsg{Type: tea.KeyEsc})
	if a.sessionSearch || a.sessionQuery != "" {
		t.Fatalf("esc should clear the search: search=%v query=%q", a.sessionSearch, a.sessionQuery)
	}
	if a.state != stateSessions {
		t.Error("first esc should keep the modal open")
	}
	// a second esc closes the modal
	a.handleSessionKeys(tea.KeyMsg{Type: tea.KeyEsc})
	if a.state != stateChatting {
		t.Error("second esc should close the modal")
	}
}

func TestSessionsCursorMovesWithArrows(t *testing.T) {
	// regression: ↑↓ used to be swallowed by the modal scroll handler
	a := searchChatApp(t)
	saveOneSession(t, "one")
	saveOneSession(t, "two")
	a.hist, _ = storage.LoadHistory()
	a.state = stateSessions

	if a.sessionCursor != 0 {
		t.Fatalf("cursor starts at 0, got %d", a.sessionCursor)
	}
	a.handleSessionKeys(tea.KeyMsg{Type: tea.KeyDown})
	if a.sessionCursor != 1 {
		t.Fatalf("↓ should move the cursor to 1, got %d", a.sessionCursor)
	}
	a.handleSessionKeys(tea.KeyMsg{Type: tea.KeyUp})
	if a.sessionCursor != 0 {
		t.Fatalf("↑ should move the cursor back to 0, got %d", a.sessionCursor)
	}
}

func TestSessionsPinTogglesAndRenders(t *testing.T) {
	a := searchChatApp(t)
	saveOneSession(t, "pin me")
	a.hist, _ = storage.LoadHistory()
	a.state = stateSessions

	a.handleSessionKeys(keyRunes("p"))

	h, _ := storage.LoadHistory()
	if len(h.Sessions) != 1 || !h.Sessions[0].Pinned {
		t.Fatalf("session should be pinned: %+v", h.Sessions)
	}

	// the row renders the pin marker
	body := stripANSI(a.renderSessionsBody(CurrentTheme))
	if !strings.Contains(body, "📌") {
		t.Errorf("sessions body missing the pin marker:\n%s", body)
	}

	// p again unpins
	a.handleSessionKeys(keyRunes("p"))
	h, _ = storage.LoadHistory()
	if h.Sessions[0].Pinned {
		t.Error("second p should unpin")
	}
}

func TestSessionsRenderShowsTitle(t *testing.T) {
	a := searchChatApp(t)
	a.hist = &storage.History{Sessions: []storage.Session{
		{ID: "1", Model: "llama3.2", Title: "my custom title", UpdatedAt: time.Now(),
			Messages: []ollama.Message{{Role: "user", Content: "whatever"}}},
		{ID: "2", Model: "llama3.2", UpdatedAt: time.Now(),
			Messages: []ollama.Message{{Role: "user", Content: "derived from first message"}}},
	}}
	a.state = stateSessions

	body := stripANSI(a.renderSessionsBody(CurrentTheme))
	if !strings.Contains(body, "my custom title") {
		t.Errorf("explicit title not rendered:\n%s", body)
	}
	if !strings.Contains(body, "derived from first message") {
		t.Errorf("derived title not rendered:\n%s", body)
	}
}
