package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"
	"github.com/CuriouzK0d3r/PrettyLama/storage"
)

// TestExportCommandWritesTranscript verifies /export renders every message
// kind into a named .md under ~/.prettylama/saves/.
func TestExportCommandWritesTranscript(t *testing.T) {
	a := searchChatApp(t)
	a.messages = []ChatMessage{
		{Role: "user", Content: "what is go?", Time: time.Now(),
			Attachments: []ollama.Attachment{{Name: "notes.txt", Size: 10, Kind: "text"}}},
		{Role: "assistant", Content: "a compiled language.", Time: time.Now(),
			Thinking: "thinking about go"},
		{Role: "tool", Name: "read_file", Content: "file bytes", Time: time.Now()},
		{Role: "search", Content: "go news", Time: time.Now(),
			Results: []ollama.WebSearchResult{{Title: "Go 1.26", URL: "https://go.dev"}}},
	}

	a.input.SetValue("/export my notes")
	cmd := a.SlashCommand()
	runCmd(a, cmd)

	msg := lastSystem(a)
	if !strings.Contains(msg, "Exported chat to") {
		t.Fatalf("missing export confirmation: %q", msg)
	}

	home, _ := os.UserHomeDir()
	path := filepath.Join(home, ".prettylama", "saves", "my notes.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("transcript not written: %v", err)
	}
	doc := string(data)
	for _, want := range []string{
		"## 🧑 user", "what is go?",
		"## 🤖", "a compiled language.",
		"thinking: thinking about go",
		"tool read_file", "file bytes",
		"web search — go news", "https://go.dev",
		"notes.txt",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("transcript missing %q", want)
		}
	}
}

// TestExportRefusesWhileStreaming verifies /export waits for the stream.
func TestExportRefusesWhileStreaming(t *testing.T) {
	chatTestServer(t, []string{"x"}, nil)
	a := searchChatApp(t)
	a.messages = []ChatMessage{{Role: "user", Content: "hi"}}

	a.input.SetValue("hi")
	a.sendMessage()

	a.input.SetValue("/export")
	cmd := a.SlashCommand()
	if cmd != nil {
		runCmd(a, cmd)
	}
	if msg := lastSystem(a); !strings.Contains(msg, "Wait for the current reply") {
		t.Errorf("expected the wait notice, got %q", msg)
	}

	drainStream(a)
}

// TestExportEmptyChat verifies the empty-transcript guard.
func TestExportEmptyChat(t *testing.T) {
	a := searchChatApp(t)
	a.input.SetValue("/export")
	cmd := a.SlashCommand()
	if cmd != nil {
		runCmd(a, cmd)
	}
	if msg := lastSystem(a); !strings.Contains(msg, "Nothing to export") {
		t.Errorf("expected the empty note, got %q", msg)
	}
}

// TestSaveWithTitleAndAutoTitle covers /save <title>, derived titles and
// the title surviving restore → resave.
func TestSaveWithTitleAndAutoTitle(t *testing.T) {
	a := searchChatApp(t)
	a.messages = []ChatMessage{
		{Role: "user", Content: "hello world"},
		{Role: "assistant", Content: "hi", Time: time.Now()},
	}

	// /save <title> names the session
	a.input.SetValue("/save my session")
	cmd := a.SlashCommand()
	runCmd(a, cmd)

	h, err := storage.LoadHistory()
	if err != nil {
		t.Fatalf("load history: %v", err)
	}
	if len(h.Sessions) != 1 || h.Sessions[0].Title != "my session" {
		t.Fatalf("saved title = %+v, want %q", h.Sessions, "my session")
	}

	// a bare /save derives the title from the first user message
	a.messages = []ChatMessage{{Role: "user", Content: "explain quicksort"}}
	a.sessionTitle = ""
	a.input.SetValue("/save")
	runCmd(a, a.SlashCommand())

	h, _ = storage.LoadHistory()
	if h.Sessions[1].Title != "explain quicksort" {
		t.Errorf("derived title = %q, want %q", h.Sessions[1].Title, "explain quicksort")
	}

	// restoring a session keeps its title for the next save
	a.restoreSession(h.Sessions[0])
	if a.sessionTitle != "my session" {
		t.Errorf("sessionTitle after restore = %q, want %q", a.sessionTitle, "my session")
	}

	// new chat forgets the title
	a.newChat()
	if a.sessionTitle != "" {
		t.Errorf("sessionTitle should clear on new chat, got %q", a.sessionTitle)
	}
}
