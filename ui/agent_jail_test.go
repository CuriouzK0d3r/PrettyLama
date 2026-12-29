package ui

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// jailFixture builds project/ (the working directory) next to outside/, with
// symlinks inside the project pointing in, out, and nowhere:
//
//	project/inlink   -> project/src
//	project/outlink  -> outside
//	project/dangling -> outside/missing.txt (doesn't exist)
//	project/loop     -> project/loop
func jailFixture(t *testing.T) (project, outside string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need extra privileges on Windows")
	}
	root := t.TempDir()
	project = filepath.Join(root, "project")
	outside = filepath.Join(root, "outside")
	for _, d := range []string{filepath.Join(project, "src"), outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	links := map[string]string{
		"inlink":   filepath.Join(project, "src"),
		"outlink":  outside,
		"dangling": filepath.Join(outside, "missing.txt"),
		"loop":     filepath.Join(project, "loop"),
	}
	for name, target := range links {
		if err := os.Symlink(target, filepath.Join(project, name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(project)
	return project, outside
}

func TestJailRejectsSymlinkEscapes(t *testing.T) {
	jailFixture(t)
	for _, p := range []string{
		"outlink",
		"outlink/file.txt",
		"outlink/new/nested/dirs/file.txt", // missing dirs behind an outward link
		"dangling",                         // writing would create outside/missing.txt
		"loop/file.txt",
		"../outside/file.txt",
		"/etc/passwd",
	} {
		if got, err := resolveAgentPath(p); err == nil {
			t.Errorf("resolveAgentPath(%q) = %q, want an error", p, got)
		}
	}
}

func TestJailAllowsPathsInsideProject(t *testing.T) {
	jailFixture(t)
	for _, p := range []string{".", "src", "inlink/file.go", "new/nested/dir/file.txt", "src/../README.md"} {
		if _, err := resolveAgentPath(p); err != nil {
			t.Errorf("resolveAgentPath(%q): %v, want it allowed", p, err)
		}
	}
}

func TestWriteFileCannotEscapeThroughSymlinks(t *testing.T) {
	_, outside := jailFixture(t)
	for _, p := range []string{"outlink/new/pwned.txt", "dangling"} {
		if r := writeFileTool(p, "x"); !r.IsErr {
			t.Errorf("writeFileTool(%q) succeeded: %s", p, r.Output)
		}
	}
	entries, _ := os.ReadDir(outside)
	if len(entries) != 0 {
		t.Fatalf("files were created outside the project: %v", entries)
	}
}

// FuzzResolveAgentPath checks the jail's core promise on arbitrary input:
// whatever path it accepts, the real location it points at (symlinks
// resolved as far as the path exists) lies inside the project.
func FuzzResolveAgentPath(f *testing.F) {
	for _, s := range []string{
		"", ".", "..", "a/b/c", "../x", "/abs", "src/../..", "outlink/x", "outlink/../src",
		"inlink/../../outside", "dangling", "loop/x", "./././src", "src//file", "a\x00b",
		"new/outlink/x", "src/../outlink/new/dir",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, p string) {
		project, _ := jailFixture(t)
		full, err := resolveAgentPath(p)
		if err != nil {
			return
		}
		real, err := resolveExistingPrefix(full)
		if err != nil {
			t.Fatalf("accepted %q -> %q, but it does not resolve: %v", p, full, err)
		}
		proj, _ := filepath.EvalSymlinks(project)
		if real != proj && !strings.HasPrefix(real, proj+string(filepath.Separator)) {
			t.Fatalf("accepted %q, which really points at %q (outside %q)", p, real, proj)
		}
	})
}
