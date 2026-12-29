package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// mentionApp builds a chatting app whose @-mention walk root is a small
// temp tree: two attachable files, one non-attachable file, and one
// excluded directory.
func mentionApp(t *testing.T) (*App, string) {
	t.Helper()
	a := newTestApp(t)
	dir := t.TempDir()
	write := func(rel, content string) {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("notes.md", "notes")
	write("sub/report.md", "report")
	write("junk.bin", "junk")
	write("node_modules/x.js", "x")
	a.mentionDir = dir
	a.chatModel = "llama3.2"
	a.state = stateChatting
	return a, dir
}

func typeKeys(a *App, s string) {
	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
}

func TestMentionToken(t *testing.T) {
	tests := []struct {
		name  string
		value string
		pos   int
		start int
		query string
		ok    bool
	}{
		{"bare at at pos 0", "@", 0, 0, "", true},
		{"token after space", "see @no", 7, 4, "no", true},
		{"mid-word at never triggers", "see@no", 7, 0, "", false},
		{"space in query closes", "@a b", 4, 0, "", false},
		{"second token wins", "hi @a @b", 8, 6, "b", true},
		{"pos beyond len clamps", "@ab", 10, 0, "ab", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start, query, ok := mentionToken(tt.value, tt.pos)
			if ok != tt.ok {
				t.Fatalf("mentionToken(%q, %d) ok = %v, want %v", tt.value, tt.pos, ok, tt.ok)
			}
			if ok && (start != tt.start || query != tt.query) {
				t.Fatalf("mentionToken(%q, %d) = (%d, %q), want (%d, %q)",
					tt.value, tt.pos, start, query, tt.start, tt.query)
			}
		})
	}
}

func TestMentionPopupFlow(t *testing.T) {
	a, _ := mentionApp(t)

	typeKeys(a, "see ")
	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("@")})
	if !a.atWalking {
		t.Fatal("typing @ should start the background walk")
	}

	a.Update(filesWalkedMsg{root: a.atWalkRoot, hits: walkAttachableFiles(a.mentionDir)})
	if len(a.atMatches) == 0 {
		t.Fatal("bare @ should list files once the walk lands")
	}

	typeKeys(a, "rep")
	if len(a.atMatches) != 1 || a.atMatches[0].rel != "sub/report.md" {
		t.Fatalf("matches = %v, want exactly [sub/report.md]", rels(a.atMatches))
	}
	if !strings.Contains(stripANSI(a.View()), "sub/report.md") {
		t.Fatal("popup should render the match in the view")
	}

	a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(a.pending) != 1 {
		t.Fatalf("pending = %d, want 1", len(a.pending))
	}
	if a.pending[0].Name != "report.md" {
		t.Fatalf("attached %q, want report.md", a.pending[0].Name)
	}
	if a.input.Value() != "see " {
		t.Fatalf("input = %q, want %q (token stripped)", a.input.Value(), "see ")
	}
	if pos := a.cursorPos(); pos != len("see ") {
		t.Fatalf("cursor = %d, want %d (end of input)", pos, len("see "))
	}
	if a.atMatches != nil || a.atCursor != 0 || a.atQuery != "" {
		t.Fatal("selection should clear the popup state")
	}
	if strings.Contains(stripANSI(a.View()), "sub/report.md") {
		t.Fatal("popup should be gone after selection")
	}
}

func TestMentionBareAtListsFiles(t *testing.T) {
	a, _ := mentionApp(t)

	typeKeys(a, "@")
	a.Update(filesWalkedMsg{root: a.atWalkRoot, hits: walkAttachableFiles(a.mentionDir)})
	if len(a.atMatches) == 0 || len(a.atMatches) > mentionMaxMatches {
		t.Fatalf("atMatches = %d, want 1..%d", len(a.atMatches), mentionMaxMatches)
	}

	a.Update(tea.KeyMsg{Type: tea.KeyDown})
	if a.atCursor != 1 {
		t.Fatalf("atCursor = %d, want 1 after down", a.atCursor)
	}
}

func TestMentionEscDismisses(t *testing.T) {
	a, _ := mentionApp(t)

	typeKeys(a, "@")
	a.Update(filesWalkedMsg{root: a.atWalkRoot, hits: walkAttachableFiles(a.mentionDir)})
	if len(a.atMatches) == 0 {
		t.Fatal("precondition: matches should show")
	}

	a.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if a.atMatches != nil || a.atCursor != 0 {
		t.Fatal("esc should dismiss the popup")
	}
	if a.input.Value() != "@" {
		t.Fatalf("input = %q, want unchanged @", a.input.Value())
	}
	if len(a.pending) != 0 {
		t.Fatalf("esc attached %d files, want none", len(a.pending))
	}
}

func TestMentionMidWordNoTrigger(t *testing.T) {
	a, _ := mentionApp(t)

	typeKeys(a, "mail@ex")
	if a.atWalking || a.atIndexed {
		t.Fatal("mid-word @ must not start the walk")
	}
	if a.atMatches != nil {
		t.Fatal("mid-word @ must not show matches")
	}
	if out := stripANSI(a.View()); strings.Contains(out, "indexing files…") {
		t.Fatalf("popup rendered for mid-word @:\n%s", out)
	}
}

func TestMentionSuppressedInSlashCommand(t *testing.T) {
	a, _ := mentionApp(t)

	typeKeys(a, "/file @no")
	if a.atWalking || a.atIndexed {
		t.Fatal("slash-command context must not start the walk")
	}
	if a.atMatches != nil {
		t.Fatal("no popup in slash-command context")
	}
}
