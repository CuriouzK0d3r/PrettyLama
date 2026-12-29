package storage

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// SaveResponseMarkdown exports a single assistant response to
// ~/.prettylama/saves/response-<timestamp>.md (with a -N suffix when the name
// is already taken) and returns the resulting file path.
func SaveResponseMarkdown(model, content string) (string, error) {
	dir, err := getDir()
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, "saves")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}

	base := "response-" + time.Now().Format("20060102-150405")
	path := filepath.Join(dir, base+".md")
	for n := 2; ; n++ {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			break
		}
		path = filepath.Join(dir, fmt.Sprintf("%s-%d.md", base, n))
	}

	var sb strings.Builder
	sb.WriteString("---\n")
	sb.WriteString("model: " + model + "\n")
	sb.WriteString("saved: " + time.Now().Format("2006-01-02 15:04") + "\n")
	sb.WriteString("---\n\n")
	sb.WriteString(strings.TrimSpace(content))
	sb.WriteString("\n")

	// Write to a temp file and rename for atomicity, mirroring SaveHistory.
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(sb.String()), 0644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		return "", err
	}
	return path, nil
}

// SavePlanMarkdown writes (or rewrites) a plan checklist as
// ~/.prettylama/saves/plan-<timestamp>.md. When existing is non-empty the
// same file is rewritten in place; otherwise a fresh timestamped name is
// allocated and returned. Atomic via temp-file rename, mirroring
// SaveResponseMarkdown.
func SavePlanMarkdown(existing string, doc string) (string, error) {
	dir, err := getDir()
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, "saves")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}

	path := existing
	if path == "" {
		base := "plan-" + time.Now().Format("20060102-150405")
		path = filepath.Join(dir, base+".md")
		for n := 2; ; n++ {
			if _, err := os.Stat(path); os.IsNotExist(err) {
				break
			}
			path = filepath.Join(dir, fmt.Sprintf("%s-%d.md", base, n))
		}
	}

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(doc), 0644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		return "", err
	}
	return path, nil
}

// SaveTranscriptMarkdown exports a full conversation to
// ~/.prettylama/saves/<name>.md (default name "chat-<timestamp>"; a -N
// suffix is added when the name is already taken) and returns the resulting
// path. name is sanitized: path separators and exotic characters become
// dashes, a trailing .md is stripped, and an empty/unsanitizable name falls
// back to the timestamped default. Atomic via temp-file rename.
func SaveTranscriptMarkdown(name, doc string) (string, error) {
	dir, err := getDir()
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, "saves")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}

	base := sanitizeExportName(name)
	if base == "" {
		base = "chat-" + time.Now().Format("20060102-150405")
	}
	path := filepath.Join(dir, base+".md")
	for n := 2; ; n++ {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			break
		}
		path = filepath.Join(dir, fmt.Sprintf("%s-%d.md", base, n))
	}

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(doc), 0644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		return "", err
	}
	return path, nil
}

// sanitizeExportName reduces a user-supplied file name to something safe:
// keep letters, digits, dash, underscore, dot and spaces; everything else
// (path separators, quotes, control characters) becomes a dash. A name that
// sanitizes to nothing (or to a bare extension) yields "" so callers can
// fall back to the default.
func sanitizeExportName(s string) string {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), ".md"))
	var sb strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			sb.WriteRune(r)
		case r == '-', r == '_', r == '.', r == ' ':
			sb.WriteRune(r)
		default:
			sb.WriteRune('-')
		}
	}
	out := strings.Trim(strings.TrimSpace(sb.String()), "-.")
	if len(out) > 80 {
		out = strings.TrimSpace(out[:80])
	}
	return out
}
