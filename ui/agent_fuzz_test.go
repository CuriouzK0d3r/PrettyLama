package ui

import (
	"strings"
	"testing"
)

// FuzzIsGitRefSafe checks that any ref git_show/git_push accept can't be
// read by git as a flag, a range or a second argument.
func FuzzIsGitRefSafe(f *testing.F) {
	for _, s := range []string{
		"HEAD", "HEAD~2", "main", "feature/x", "v1.2.3", "abc123", "-p", "--output=/tmp/x",
		"a..b", "a...b", "~1", "^HEAD", "a b", "a;rm -rf /", "$(id)", "@{u}", "a\nb", "ü",
		strings.Repeat("a", 201),
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, ref string) {
		if !isGitRefSafe(ref) {
			return
		}
		if ref == "" || len(ref) > 200 {
			t.Fatalf("accepted ref of length %d", len(ref))
		}
		if strings.HasPrefix(ref, "-") {
			t.Fatalf("accepted %q, which git would parse as a flag", ref)
		}
		if strings.Contains(ref, "..") {
			t.Fatalf("accepted %q, which git would parse as a range", ref)
		}
		for _, r := range ref {
			ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_-./~^", r)
			if !ok {
				t.Fatalf("accepted %q containing %q", ref, r)
			}
		}
	})
}

// FuzzResolveEditRange checks the fuzzy edit matcher never panics, keeps its
// scores in range, and that an accepted edit really contains the new text.
func FuzzResolveEditRange(f *testing.F) {
	f.Add("a\nb\nc\n", "b", "B")
	f.Add("func f() {\n\treturn 1\n}\n", "func f() {\n    return 1\n}", "func f() {\n\treturn 2\n}")
	f.Add("x\r\ny\r\n", "y", "z")
	f.Add("same\nsame\n", "same", "other")
	f.Add("", "", "")
	f.Add("one line no newline", "one line", "replaced")
	f.Fuzz(func(t *testing.T, content, oldString, newString string) {
		if len(content) > 4096 || len(oldString) > 1024 {
			return // the Levenshtein pass is quadratic; keep runs fast
		}
		res, ok := resolveEditRange(content, oldString, newString)
		if res.Note == "" {
			t.Fatalf("no explanation for outcome ok=%v", ok)
		}
		if !ok {
			return
		}
		for _, line := range splitLines(newString) {
			if !strings.Contains(res.NewContent, line) {
				t.Fatalf("accepted edit dropped new line %q:\n%s", line, res.NewContent)
			}
		}
		if r := levenshteinRatio(oldString, content); r < 0 || r > 1 {
			t.Fatalf("similarity %v out of [0,1]", r)
		}
	})
}
