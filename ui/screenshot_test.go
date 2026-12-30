package ui

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CuriouzK0d3r/PrettyLama/internal/testhome"
	"github.com/CuriouzK0d3r/PrettyLama/ollama"
	"github.com/CuriouzK0d3r/PrettyLama/storage"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// dumpImage writes a small colorful test PNG and returns its path.
func dumpImage(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "screenshot.png")
	img := image.NewRGBA(image.Rect(0, 0, 48, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 48; x++ {
			img.Set(x, y, color.RGBA{
				R: uint8(40 + x*4),
				G: uint8(60 + y*9),
				B: uint8(180 - x*2),
				A: 255,
			})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDumpScreens(t *testing.T) {
	if os.Getenv("DUMP_SCREENS") == "" {
		t.Skip("set DUMP_SCREENS=1 to dump")
	}

	lipgloss.SetColorProfile(termenv.TrueColor)

	testhome.Set(t, t.TempDir())
	a := NewApp()
	a.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	a.mascotFrame = 12

	dir := os.Getenv("DUMP_DIR")
	if dir == "" {
		dir = "/tmp/prettylama-screens"
	}
	os.MkdirAll(dir, 0o755)

	dump := func(name string, view string) {
		os.WriteFile(dir+"/"+name+".ansi", []byte(view), 0o644)
		os.WriteFile(dir+"/"+name+".txt", []byte(stripANSI(view)), 0o644)
	}

	dump("1-loading", a.View())

	a.models = []ollama.Model{
		{Name: "llama3.2:latest", Size: 2019393189},
		{Name: "deepseek-r1:14b", Size: 8988712314},
		{Name: "qwen2.5-coder:7b", Size: 4683087531},
		{Name: "mistral:7b", Size: 4109865608},
		{Name: "gpt-oss:cloud", Size: 0},
	}
	a.filterModels()
	a.state = stateModelPicker
	a.cursor = 1
	dump("2-picker", a.View())

	a.chatModel = "deepseek-r1:14b"
	a.state = stateChatting
	a.messages = []ChatMessage{
		{Role: "system", Content: "System prompt set: be concise", Time: time.Now()},
		{Role: "user", Content: "hey! can you show me a quick example of a goroutine with a channel?", Time: time.Now()},
		{Role: "assistant", Content: "Sure! Here's a minimal example:\n\n```go\nfunc main() {\n    ch := make(chan int)\n    go func() { ch <- 42 }()\n    fmt.Println(<-ch)\n}\n```\n\n**Key points:**\n\n1. `go func()` starts the goroutine\n2. the channel synchronizes both sides\n\n> Channels are the preferred way to pass data between goroutines.\n\n---\nHope that helps!", Time: time.Now()},
	}
	a.showWelcome = false
	a.refreshChatView()
	dump("3-chat", a.View())

	a.streaming = true
	a.mascotFrame = 36
	a.refreshChatView()
	dump("4-streaming", a.View())
	a.mascotFrame = 12
	dump("4b-thinking", a.View())
	a.streaming = false
	a.streamingRaw.Reset()
	a.refreshChatView()

	a.showWelcome = true
	a.messages = nil
	a.refreshChatView()
	dump("5-welcome", a.View())
	a.showWelcome = false

	a.messages = []ChatMessage{
		{Role: "user", Content: "hi", Time: time.Now()},
	}
	a.refreshChatView()
	a.showHelp = true
	dump("6-help", a.View())
	a.showHelp = false

	a.searching = true
	a.searchQuery = "go 1.26 release notes"
	a.searchCount = 8
	a.mascotFrame = 20
	a.refreshChatView()
	dump("8-searching", a.View())

	a.searching = false
	a.searchQuery = ""
	a.searchCount = 0
	a.messages = []ChatMessage{
		{Role: "user", Content: "/search go 1.26 release notes", Time: time.Now()},
		{Role: "search", Content: "go 1.26 release notes", Time: time.Now(), Results: []ollama.WebSearchResult{
			{Title: "Go 1.26 Release Notes - The Go Programming Language", URL: "https://go.dev/doc/go1.26", Content: "Go 1.26 adds experimental support for the new swiss table map implementation, improves runtime performance, and includes the usual assorted bug fixes and minor changes across the standard library and toolchain."},
			{Title: "Go 1.26: what's new in the next release", URL: "https://example.com/blog/go-1-26-deep-dive", Content: "A deep dive into the upcoming Go release: crypto updates, faster GC, and improvements to the time package that everyone has been waiting for since the original proposal landed five years ago."},
			{Title: "Release history", URL: "https://go.dev/doc/devel/release", Content: "Historical release notes and milestones for every Go release going back to Go 1."},
		}},
		{Role: "assistant", Content: "Here's a summary of what Go 1.26 brings:\n\n- **Swiss table maps** — faster lookups\n- Better runtime performance\n\nSources above — want details on any of them?", Time: time.Now()},
	}
	a.mascotFrame = 0
	a.refreshChatView()
	a.chatView.GotoTop()
	dump("9-search-results", a.View())
	a.chatView.GotoBottom()

	a.summarizing = true
	a.streaming = true
	a.streamingRaw.WriteString("Go 1.26 focuses on runtime improvements:\n\n- **Swiss table maps** [1] deliver faster lookups\n")
	a.refreshChatView()
	dump("10-summarizing", a.View())
	a.streaming = false
	a.summarizing = false
	a.streamingRaw.Reset()
	a.refreshChatView()

	a.state = stateError
	a.errorMsg = "failed to connect to ollama: connection refused"
	dump("7-error", a.View())

	a.state = stateChatting
	imgPath := dumpImage(t)
	a.messages = []ChatMessage{
		{Role: "user", Content: "review these files for me", Time: time.Now(), Attachments: []ollama.Attachment{
			{Name: "main.go", Size: 2048, Kind: "text", Text: "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"hello\")\n}"},
			{Name: "notes.md", Size: 24018, Kind: "text", Text: "# Project notes\n\n- ship the attachment feature\n- write tests\n- update the README", Truncated: true},
			{Name: "screenshot.png", Path: imgPath, Size: 524288, Kind: "image", Width: 48, Height: 20},
		}},
		{Role: "assistant", Content: "Reviewed the code, notes, and screenshot — details below.", Time: time.Now()},
	}
	a.pending = []ollama.Attachment{
		{Name: "todo.txt", Size: 128, Kind: "text", Text: "buy oats"},
		{Name: "llama.jpg", Size: 153600, Kind: "image", Width: 640, Height: 480},
	}
	a.refreshChatView()
	dump("11-attachments", a.View())
	a.pending = nil
	a.refreshChatView()

	// file picker screen, seeded with a plausible home directory
	home, _ := os.UserHomeDir()
	os.WriteFile(filepath.Join(home, "notes.md"), []byte("# Notes\n\nhello"), 0o644)
	os.WriteFile(filepath.Join(home, "portrait.png"), []byte("fake png"), 0o644)
	os.WriteFile(filepath.Join(home, "archive.zip"), []byte("binary"), 0o644)
	os.MkdirAll(filepath.Join(home, "src"), 0o755)
	os.WriteFile(filepath.Join(home, "src", "main.go"), []byte("package main"), 0o644)
	a.pending = []ollama.Attachment{{Name: "todo.txt", Size: 128, Kind: "text"}}
	a.input.SetValue("/file")
	_, cmd := a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil {
		a.Update(cmd())
	}
	a.filePicker.SetHeight(a.filePickerHeight())
	dump("12-file-picker", a.View())

	// fuzzy search inside the file picker
	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	if cmd := walkFilesCmd(a.fpWalkRoot); cmd != nil {
		a.Update(cmd())
	}
	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("notes")})
	a.fpCursor = 0
	dump("12b-file-search", a.View())
	a.Update(tea.KeyMsg{Type: tea.KeyEsc})
	a.pending = nil
	a.state = stateChatting
	a.refreshChatView()

	// voice mode: standby, listening, transcribing and speaking states
	a.voiceMode = true
	a.voicePhase = voiceIdle
	a.mascotFrame = 12
	a.refreshChatView()
	dump("13-voice-idle", a.View())

	a.voicePhase = voiceListening
	a.mascotFrame = 24
	dump("13b-voice-listening", a.View())

	a.voicePhase = voiceTranscribing
	a.voiceProgress = "42%"
	dump("14-voice-preparing", a.View())
	a.voiceProgress = ""

	a.voicePhase = voiceResponding
	a.streaming = true
	a.streamingRaw.WriteString("Here is the spoken answer so far")
	a.mascotFrame = 30
	a.refreshChatView()
	dump("15-voice-responding", a.View())

	a.streaming = false
	a.streamingRaw.Reset()
	a.refreshChatView()
	dump("16-voice-speaking", a.View())
	a.voiceMode = false
	a.voicePhase = voiceIdle
	a.refreshChatView()

	// sessions modal: titles, pin markers, the fuzzy search row and the
	// queued-follow-up chip in the status bar
	a.hist = &storage.History{Sessions: []storage.Session{
		{ID: "1", Model: "llama3.2", Title: "go map sorting question", UpdatedAt: time.Now().Add(-2 * time.Hour),
			Messages: []ollama.Message{{Role: "user", Content: "how do I sort a map by value?"}}},
		{ID: "2", Model: "deepseek-r1:14b", UpdatedAt: time.Now().Add(-26 * time.Hour), Pinned: true,
			Messages: []ollama.Message{{Role: "user", Content: "plan a trip to Lisbon with kids"}}},
	}}
	a.state = stateSessions
	dump("17-sessions", a.View())

	a.sessionSearch = true
	a.sessionQuery = "lisbon"
	dump("17b-sessions-search", a.View())
	a.sessionSearch = false
	a.sessionQuery = ""
	a.state = stateChatting
	a.refreshChatView()

	// streaming with a queued follow-up: composer live, queue chip visible
	a.streaming = true
	a.queue = []string{"and how do I reverse it?"}
	a.refreshChatView()
	dump("18-streaming-queued", a.View())
	a.streaming = false
	a.queue = nil
	a.refreshChatView()

	// transcript search overlay: matches with the term highlighted in the
	// rows and in the viewport behind
	a.openTranscriptSearch()
	for _, r := range "notes" {
		a.handleChatKeys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(string(r))})
	}
	a.mascotFrame = 12
	dump("19-transcript-search", a.View())
	a.closeTranscriptSearch(true)
}
