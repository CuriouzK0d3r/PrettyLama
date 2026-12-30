package storage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CuriouzK0d3r/PrettyLama/internal/testhome"
	"github.com/CuriouzK0d3r/PrettyLama/ollama"
)

func TestDeriveSessionTitle(t *testing.T) {
	cases := []struct {
		name string
		msgs []ollama.Message
		want string
	}{
		{
			name: "first user message wins",
			msgs: []ollama.Message{
				{Role: "assistant", Content: "hello"},
				{Role: "user", Content: "how do I sort a map in Go?"},
			},
			want: "how do I sort a map in Go?",
		},
		{
			name: "whitespace collapses",
			msgs: []ollama.Message{
				{Role: "user", Content: "  plan   a trip\n\nto   Lisbon  "},
			},
			want: "plan a trip to Lisbon",
		},
		{
			name: "long titles truncate",
			msgs: []ollama.Message{
				{Role: "user", Content: strings.Repeat("x", 100)},
			},
			want: strings.Repeat("x", SessionTitleMax) + "…",
		},
		{
			name: "no user message falls back to any content",
			msgs: []ollama.Message{
				{Role: "assistant", Content: "greeting"},
			},
			want: "greeting",
		},
		{
			name: "empty transcript yields empty",
			msgs: []ollama.Message{{Role: "assistant", Content: "  "}},
			want: "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := DeriveSessionTitle(c.msgs); got != c.want {
				t.Errorf("DeriveSessionTitle = %q, want %q", got, c.want)
			}
		})
	}
}

func TestSaveSessionTitles(t *testing.T) {
	testhome.Set(t, t.TempDir())

	// explicit title is kept verbatim
	if err := SaveSession("llama3.2", []ollama.Message{{Role: "user", Content: "hi"}}, "My chat"); err != nil {
		t.Fatalf("save: %v", err)
	}
	h, _ := LoadHistory()
	if h.Sessions[0].Title != "My chat" {
		t.Errorf("title = %q, want %q", h.Sessions[0].Title, "My chat")
	}

	// missing title derives from the first user message
	if err := SaveSession("llama3.2", []ollama.Message{{Role: "user", Content: "explain quicksort"}}, ""); err != nil {
		t.Fatalf("save: %v", err)
	}
	h, _ = LoadHistory()
	if h.Sessions[1].Title != "explain quicksort" {
		t.Errorf("derived title = %q, want %q", h.Sessions[1].Title, "explain quicksort")
	}
}

func TestHistoryLimitKeepsRecent(t *testing.T) {
	testhome.Set(t, t.TempDir())

	for i := 0; i < 25; i++ {
		if err := SaveSessionWithLimit("llama3.2", []ollama.Message{{Role: "user", Content: "m"}}, "", 10); err != nil {
			t.Fatalf("save %d: %v", i, err)
		}
	}
	h, _ := LoadHistory()
	if len(h.Sessions) != 10 {
		t.Fatalf("got %d sessions, want the limit of 10", len(h.Sessions))
	}
}

func TestPinnedSessionsSurviveTrim(t *testing.T) {
	testhome.Set(t, t.TempDir())

	// pin the first session so the trim must keep it despite the cap
	if err := SaveSessionWithLimit("llama3.2", []ollama.Message{{Role: "user", Content: "first"}}, "", 3); err != nil {
		t.Fatalf("save: %v", err)
	}
	h, _ := LoadHistory()
	if err := SetSessionPinned(h.Sessions[0].ID, true); err != nil {
		t.Fatalf("pin: %v", err)
	}

	for i := 0; i < 5; i++ {
		if err := SaveSessionWithLimit("llama3.2", []ollama.Message{{Role: "user", Content: "bulk"}}, "", 3); err != nil {
			t.Fatalf("save %d: %v", i, err)
		}
	}

	h, _ = LoadHistory()
	if len(h.Sessions) != 4 { // 1 pinned + 3 most recent
		t.Fatalf("got %d sessions, want 1 pinned + 3 recent", len(h.Sessions))
	}
	if !h.Sessions[0].Pinned || h.Sessions[0].Title != "first" {
		t.Errorf("pinned session not kept first: %+v", h.Sessions[0])
	}

	// unpinning works and lets a later trim drop it
	if err := SetSessionPinned(h.Sessions[0].ID, false); err != nil {
		t.Fatalf("unpin: %v", err)
	}
	h, _ = LoadHistory()
	if h.Sessions[0].Pinned {
		t.Error("session should be unpinned")
	}
}

func TestSaveTranscriptMarkdown(t *testing.T) {
	testhome.Set(t, t.TempDir())

	path, err := SaveTranscriptMarkdown("my trip", "# Hello\n\nbody")
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if filepath.Base(path) != "my trip.md" {
		t.Errorf("file = %q, want %q under saves/", filepath.Base(path), "my trip.md")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.Contains(string(data), "body") {
		t.Errorf("content lost: %q", string(data))
	}

	// unsafe names are sanitized: separators and quotes become dashes
	path2, err := SaveTranscriptMarkdown("../etc/passwd q\"uote", "x")
	if err != nil {
		t.Fatalf("save 2: %v", err)
	}
	if strings.Contains(filepath.Base(path2), "/") || strings.Contains(filepath.Base(path2), "\"") {
		t.Errorf("name not sanitized: %q", filepath.Base(path2))
	}

	// a collision appends -2
	path3, err := SaveTranscriptMarkdown("my trip", "again")
	if err != nil {
		t.Fatalf("save 3: %v", err)
	}
	if filepath.Base(path3) != "my trip-2.md" {
		t.Errorf("collision name = %q, want %q", filepath.Base(path3), "my trip-2.md")
	}

	// an empty name falls back to the timestamped default
	path4, err := SaveTranscriptMarkdown("   ", "z")
	if err != nil {
		t.Fatalf("save 4: %v", err)
	}
	if !strings.HasPrefix(filepath.Base(path4), "chat-") {
		t.Errorf("default name = %q, want chat-<timestamp>.md", filepath.Base(path4))
	}
}

func TestSessionIDsAreUniqueWithinOneSecond(t *testing.T) {
	testhome.Set(t, t.TempDir())
	msgs := []ollama.Message{{Role: "user", Content: "hi"}}
	for i := 0; i < 5; i++ {
		if err := SaveSession("llama3.2", msgs, ""); err != nil {
			t.Fatal(err)
		}
	}
	h, err := LoadHistory()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, s := range h.Sessions {
		if seen[s.ID] {
			t.Fatalf("duplicate session ID %s", s.ID)
		}
		seen[s.ID] = true
	}
}

func TestNewSessionIDSkipsTakenValues(t *testing.T) {
	now := time.Unix(0, 42)
	h := &History{Sessions: []Session{{ID: "42"}, {ID: "43"}}}
	if got := newSessionID(h, now); got != "44" {
		t.Fatalf("newSessionID = %s, want 44 (next free value)", got)
	}
}
