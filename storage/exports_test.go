package storage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CuriouzK0d3r/PrettyLama/internal/testhome"
)

func TestSaveResponseMarkdownWritesFile(t *testing.T) {
	testhome.Set(t, t.TempDir())

	content := "# Answer\n\nSome **markdown** body.\n"
	path, err := SaveResponseMarkdown("llama3.2", content)
	if err != nil {
		t.Fatalf("save: %v", err)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("home dir: %v", err)
	}
	if !strings.HasPrefix(path, filepath.Join(home, ".prettylama", "saves")) {
		t.Errorf("unexpected save location: %s", path)
	}
	if !strings.HasSuffix(path, ".md") {
		t.Errorf("expected a .md file, got %s", path)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	text := string(data)
	if !strings.Contains(text, "model: llama3.2") {
		t.Errorf("front matter missing model: %q", text)
	}
	if !strings.Contains(text, "Some **markdown** body.") {
		t.Errorf("content missing: %q", text)
	}
}

func TestSaveResponseMarkdownAvoidsCollisions(t *testing.T) {
	testhome.Set(t, t.TempDir())

	first, err := SaveResponseMarkdown("llama3.2", "one")
	if err != nil {
		t.Fatalf("save 1: %v", err)
	}
	second, err := SaveResponseMarkdown("llama3.2", "two")
	if err != nil {
		t.Fatalf("save 2: %v", err)
	}

	if first == second {
		t.Fatalf("expected distinct paths, got %s twice", first)
	}
	for _, p := range []string{first, second} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("expected %s to exist: %v", p, err)
		}
		if _, err := os.Stat(p + ".tmp"); !os.IsNotExist(err) {
			t.Errorf("temp file left behind next to %s", p)
		}
	}
}

func TestSavePlanMarkdownRewritesInPlace(t *testing.T) {
	testhome.Set(t, t.TempDir())

	p1, err := SavePlanMarkdown("", "---\ntype: plan\n---\n\n- [ ] step\n")
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if !strings.Contains(filepath.Base(p1), "plan-") || !strings.HasSuffix(p1, ".md") {
		t.Fatalf("unexpected plan path: %s", p1)
	}

	// Rewriting with the same path keeps the file, updates the content.
	p2, err := SavePlanMarkdown(p1, "---\ntype: plan\nprogress: 1/1\n---\n\n- [x] step\n")
	if err != nil {
		t.Fatalf("rewrite: %v", err)
	}
	if p2 != p1 {
		t.Fatalf("expected in-place rewrite, got new path %s", p2)
	}
	data, err := os.ReadFile(p1)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.Contains(string(data), "progress: 1/1") {
		t.Errorf("rewrite did not land: %q", data)
	}
	if _, err := os.Stat(p1 + ".tmp"); !os.IsNotExist(err) {
		t.Errorf("temp file left behind")
	}
}
