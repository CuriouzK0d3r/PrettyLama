package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func hit(rel string, size int64) fileHit {
	return fileHit{abs: "/" + rel, rel: rel, name: filepath.Base(rel), size: size}
}

func TestFuzzyScore(t *testing.T) {
	// matches
	if _, ok := fuzzyScore("app", "app.go"); !ok {
		t.Error("exact substring should match")
	}
	if _, ok := fuzzyScore("ag", "app.go"); !ok {
		t.Error("subsequence should match")
	}
	if _, ok := fuzzyScore("xyz", "app.go"); ok {
		t.Error("missing subsequence should not match")
	}
	if _, ok := fuzzyScore("", "anything"); !ok {
		t.Error("empty query should match")
	}

	// case insensitivity
	if _, ok := fuzzyScore("APP", "app.go"); !ok {
		t.Error("matching should be case-insensitive")
	}

	// ranking: exact beats prefix beats subsequence
	exact, _ := fuzzyScore("app", "app")
	prefix, _ := fuzzyScore("app", "apple")
	sub, _ := fuzzyScore("app", "a-p-p")
	if exact <= prefix || prefix <= sub {
		t.Errorf("ranking broken: exact=%d prefix=%d sub=%d", exact, prefix, sub)
	}

	// boundary bonus: matching at a separator outranks mid-word
	boundary, _ := fuzzyScore("b", "my-file-b.txt")
	mid, _ := fuzzyScore("b", "cab")
	if boundary <= mid {
		t.Errorf("boundary should outrank mid-word: boundary=%d mid=%d", boundary, mid)
	}
}

func TestFilterFileHitsOrdering(t *testing.T) {
	hits := []fileHit{
		hit("src/util/app.go", 10),
		hit("app.go", 10),
		hit("docs/approach.md", 10),
		hit("unrelated.txt", 10),
	}

	matches := filterFileHits(hits, "app", 10)
	if len(matches) != 3 {
		t.Fatalf("matches = %d, want 3: %+v", len(matches), rels(matches))
	}
	if matches[0].rel != "app.go" {
		t.Errorf("exact basename should rank first, got %q", matches[0].rel)
	}
	for _, m := range matches {
		if m.rel == "unrelated.txt" {
			t.Error("non-matching file should be filtered out")
		}
	}
}

func TestFilterFileHitsPathMatch(t *testing.T) {
	// the name alone doesn't match, but the directory path does
	hits := []fileHit{
		hit("cmd/pretty/main.go", 10),
		hit("notes.txt", 10),
	}
	matches := filterFileHits(hits, "pretty", 10)
	if len(matches) != 1 || matches[0].rel != "cmd/pretty/main.go" {
		t.Fatalf("path-only match failed: %+v", rels(matches))
	}

	// a name match outranks a path-only match even with a weaker score
	hits = append(hits, hit("pretty-notes.md", 10))
	matches = filterFileHits(hits, "pretty", 10)
	if matches[0].rel != "pretty-notes.md" {
		t.Errorf("basename hit should outrank path hit, got %q", matches[0].rel)
	}
}

func TestFilterFileHitsLimitAndEmpty(t *testing.T) {
	hits := []fileHit{hit("a.md", 1), hit("ab.md", 1), hit("abc.md", 1)}

	if got := filterFileHits(hits, "", 10); got != nil {
		t.Errorf("empty query should return no matches, got %+v", rels(got))
	}
	if got := filterFileHits(hits, "a", 2); len(got) != 2 {
		t.Errorf("limit not respected: %+v", rels(got))
	}
	if got := filterFileHits(nil, "a", 10); got != nil {
		t.Errorf("empty index should return no matches")
	}
}

func rels(hits []fileHit) []string {
	out := make([]string, len(hits))
	for i, h := range hits {
		out[i] = h.rel
	}
	return out
}

func TestWalkAttachableFiles(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.md", "hello")
	write("sub/b.txt", "b")
	write("sub/deep/c.pdf", "c")
	write("node_modules/junk.js", "junk")
	write("Library/big", "big")
	write(".hidden/x.md", "hidden")
	write("binary.bin", "\x00\x01")

	if err := os.Symlink(filepath.Join(root, "sub"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}

	hits := walkAttachableFiles(root)
	got := map[string]bool{}
	for _, h := range hits {
		got[h.rel] = true
	}

	for _, want := range []string{"a.md", "sub/b.txt", "sub/deep/c.pdf"} {
		if !got[want] {
			t.Errorf("walk should index %q, got %v", want, got)
		}
	}
	for _, banned := range []string{"node_modules/junk.js", ".hidden/x.md", "Library/big", "binary.bin", "sub"} {
		if got[banned] {
			t.Errorf("walk should skip %q", banned)
		}
	}
	for _, h := range hits {
		if !filepath.IsAbs(h.abs) {
			t.Errorf("abs path should be absolute: %q", h.abs)
		}
		if h.name != filepath.Base(h.rel) {
			t.Errorf("name = %q, want %q", h.name, filepath.Base(h.rel))
		}
	}
}

// pickerWithTree opens the picker on a small home tree, ready for search.
func pickerWithTree(t *testing.T) (*App, string) {
	t.Helper()
	a := newTestApp(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	writeHome := func(rel, content string) {
		path := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeHome("notes.md", "notes")
	// a real (minimal) PDF so attachPending can actually read it
	if err := os.MkdirAll(filepath.Join(home, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "sub", "report.pdf"),
		buildTestPDF("searchable report"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeHome("node_modules/junk.js", "junk")

	a.chatModel = "llama3.2"
	a.state = stateFilePicker
	a.filePicker.CurrentDirectory = home
	return a, home
}

func TestFilePickerSearchFlow(t *testing.T) {
	a, _ := pickerWithTree(t)

	// / enters search mode and returns the index walk
	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	if !a.fpSearch {
		t.Fatal("/ should enter search mode")
	}
	if !a.fpWalking {
		t.Error("search should start a background walk")
	}
	if a.fpWalkRoot != a.filePicker.CurrentDirectory {
		t.Errorf("walk root = %q, want the picker directory", a.fpWalkRoot)
	}
	if view := stripANSI(a.View()); !strings.Contains(view, "scanning") {
		t.Errorf("view should show the scanning status:\n%s", view)
	}

	// feed the walk result back
	cmd := walkFilesCmd(a.fpWalkRoot)
	a.Update(cmd())
	if a.fpWalking {
		t.Error("walk should be finished")
	}
	if len(a.fpIndex) == 0 {
		t.Fatalf("index should hold the attachable files: %+v", a.fpIndex)
	}

	// typing filters the index
	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("rep")})
	if len(a.fpMatches) != 1 || a.fpMatches[0].name != "report.pdf" {
		t.Fatalf("matches = %+v, want report.pdf", a.fpMatches)
	}
	view := stripANSI(a.View())
	if !strings.Contains(view, "sub/report.pdf") || !strings.Contains(view, "1 match") {
		t.Errorf("search view should list the match:\n%s", view)
	}

	// enter attaches the highlighted match and stays in search
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(a.pending) != 1 || a.pending[0].Name != "report.pdf" {
		t.Fatalf("enter should attach the match, pending = %+v", a.pending)
	}
	if a.state != stateFilePicker || !a.fpSearch {
		t.Error("picker and search should stay open for multi-attach")
	}

	// esc leaves search mode; second esc returns to chat
	a.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if a.fpSearch {
		t.Error("esc should exit search mode")
	}
	a.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if a.state != stateChatting {
		t.Fatalf("second esc should return to chat, state = %v", a.state)
	}
}

func TestFilePickerSearchBackspaceAndNoMatch(t *testing.T) {
	a, _ := pickerWithTree(t)
	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	a.fpIndex = walkAttachableFiles(a.fpWalkRoot)
	a.fpWalking = false
	a.refreshFilePickerMatches()

	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("zzz")})
	if len(a.fpMatches) != 0 {
		t.Fatalf("gibberish should not match: %+v", a.fpMatches)
	}
	if view := stripANSI(a.View()); !strings.Contains(view, "no matches") {
		t.Errorf("view should say there are no matches:\n%s", view)
	}

	a.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	a.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	a.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	if a.fpQuery != "" {
		t.Fatalf("backspace should empty the query, got %q", a.fpQuery)
	}
}

func TestFilePickerSearchRankingInView(t *testing.T) {
	a, home := pickerWithTree(t)
	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	// two index entries sharing the same real file but different rel paths:
	// the shorter exact-name match must outrank the deeply nested one
	real := filepath.Join(home, "notes.md")
	a.fpIndex = append(a.fpIndex,
		fileHit{abs: real, rel: "deep/nested/dir/notes.md", name: "notes.md", size: 100},
		fileHit{abs: real, rel: "notes.md", name: "notes.md", size: 12},
	)
	a.fpWalking = false
	a.refreshFilePickerMatches()

	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("notes")})
	if a.fpMatches[0].rel != "notes.md" {
		t.Fatalf("shorter exact-name match should rank first, got %+v", a.fpMatches)
	}

	// down moves the cursor; enter attaches the newly highlighted file
	a.Update(tea.KeyMsg{Type: tea.KeyDown})
	if a.fpCursor != 1 {
		t.Fatalf("cursor = %d, want 1", a.fpCursor)
	}
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(a.pending) != 1 || a.pending[0].Name != "notes.md" {
		t.Fatalf("enter should attach the highlighted match, pending = %+v", a.pending)
	}
}

func TestFilePickerStaleWalkIgnored(t *testing.T) {
	a, _ := pickerWithTree(t)
	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})

	// the user exits search before the walk lands
	a.Update(tea.KeyMsg{Type: tea.KeyEsc})
	a.Update(filesWalkedMsg{root: a.fpWalkRoot, hits: []fileHit{hit("late.md", 1)}})

	if a.fpSearch {
		t.Error("stale walk must not re-enter search mode")
	}
	if len(a.fpIndex) != 0 {
		t.Errorf("stale walk must not populate the index: %+v", a.fpIndex)
	}
}
