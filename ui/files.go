package ui

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
)

// fileSearchLimits bound the recursive walk behind fuzzy search so scanning
// a huge tree (e.g. the home directory) stays fast and predictable.
const (
	fileSearchMaxEntries = 20000
	fileSearchMaxDepth   = 10
)

// fileSearchExcludedDirs are non-hidden directory names skipped during the
// walk — dependency/system trees that are enormous and never hold files a
// user wants to attach.
var fileSearchExcludedDirs = map[string]bool{
	"node_modules":  true,
	"__pycache__":   true,
	"vendor":        true,
	"Library":       true, // macOS home system tree
	"Applications":  true,
	"Windows":       true,
	"Program Files": true,
}

// fileHit is one searchable file: its absolute path, its path relative to
// the search root, its basename, and its size.
type fileHit struct {
	abs  string
	rel  string
	name string
	size int64
}

// filesWalkedMsg carries the results of the picker's background directory
// walk. root is echoed back so a stale walk can be detected if the user
// cancelled search mode before it finished.
type filesWalkedMsg struct {
	root string
	hits []fileHit
	err  error
}

// walkAttachableFiles recursively indexes attachable files under root.
// Hidden entries (leading dot), symlinks and excluded directories are
// skipped; the walk stops early at the entry/depth caps.
func walkAttachableFiles(root string) []fileHit {
	var hits []fileHit

	var walk func(dir string, rel string, depth int)
	walk = func(dir string, rel string, depth int) {
		if len(hits) >= fileSearchMaxEntries || depth > fileSearchMaxDepth {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if len(hits) >= fileSearchMaxEntries {
				return
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			childRel := name
			if rel != "" {
				childRel = rel + "/" + name
			}
			if entry.IsDir() {
				if fileSearchExcludedDirs[name] {
					continue
				}
				walk(filepath.Join(dir, name), childRel, depth+1)
				continue
			}
			if !entry.Type().IsRegular() {
				continue // symlinks and special files
			}
			if !isAttachableFile(name) {
				continue
			}
			size := int64(0)
			if info, err := entry.Info(); err == nil {
				size = info.Size()
			}
			hits = append(hits, fileHit{
				abs:  filepath.Join(dir, name),
				rel:  childRel,
				name: name,
				size: size,
			})
		}
	}

	walk(root, "", 0)
	return hits
}

// walkFilesCmd indexes the picker's current directory in the background so
// keystrokes only ever filter an in-memory list.
func walkFilesCmd(root string) tea.Cmd {
	return func() tea.Msg {
		return filesWalkedMsg{root: root, hits: walkAttachableFiles(root)}
	}
}

// isBoundary reports whether prev is a character that starts a new "word"
// inside a path: a match right after one of these outranks a match mid-word.
func isBoundary(prev byte) bool {
	switch prev {
	case '/', '-', '_', '.', ' ', '~':
		return true
	}
	return false
}

// fuzzyScore scores query against target as a case-insensitive ordered
// subsequence match. Returns false when the query is not a subsequence of
// the target. Bonuses follow the usual fzf heuristics: consecutive matches,
// word boundaries, prefix and exact matches.
func fuzzyScore(query, target string) (int, bool) {
	if query == "" {
		return 0, true
	}
	query = strings.ToLower(query)
	target = strings.ToLower(target)
	if query == target {
		return 10000, true
	}

	score := 0
	ti := 0 // byte index into target
	for qi := 0; qi < len(query); qi++ {
		q := query[qi]
		found := -1
		for j := ti; j < len(target); j++ {
			if target[j] == q {
				found = j
				break
			}
		}
		if found < 0 {
			return 0, false
		}
		score += 8 // base per matched char
		if found == ti && qi > 0 {
			score += 12 // consecutive with previous match
		}
		if found == 0 {
			score += 24 // anchored at start
		} else if isBoundary(target[found-1]) {
			score += 14 // word boundary
		}
		ti = found + 1
	}

	if strings.HasPrefix(target, query) {
		score += 60
	}
	// prefer shorter targets on equal structure
	score -= len(target) / 4
	if score < 1 {
		score = 1
	}
	return score, true
}

// fuzzyFileScore scores one hit against the query. The basename is scored
// first (name matches outrank path matches); if the name alone doesn't
// match, the relative path is tried at a discount.
func fuzzyFileScore(hit fileHit, query string) (int, bool) {
	if s, ok := fuzzyScore(query, hit.name); ok {
		// a direct basename hit is strong on its own; the path score only
		// breaks ties between files with identically-scoring names
		pathScore, _ := fuzzyScore(query, hit.rel)
		return s*4 + pathScore/8, true
	}
	s, ok := fuzzyScore(query, hit.rel)
	if !ok {
		return 0, false
	}
	// path-only matches rank below every name match
	return s, true
}

// filterFileHits returns up to limit hits matching the fuzzy query, ranked
// best first. An empty query returns no matches (the search screen shows a
// hint instead of flooding the user with every indexed file).
func filterFileHits(hits []fileHit, query string, limit int) []fileHit {
	query = strings.TrimSpace(query)
	if query == "" || len(hits) == 0 || limit <= 0 {
		return nil
	}

	type ranked struct {
		hit   fileHit
		score int
	}
	matches := make([]ranked, 0, 64)
	for _, hit := range hits {
		if s, ok := fuzzyFileScore(hit, query); ok {
			matches = append(matches, ranked{hit: hit, score: s})
		}
	}

	sort.Slice(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		if len(matches[i].hit.rel) != len(matches[j].hit.rel) {
			return len(matches[i].hit.rel) < len(matches[j].hit.rel)
		}
		return matches[i].hit.rel < matches[j].hit.rel
	})

	if len(matches) > limit {
		matches = matches[:limit]
	}
	out := make([]fileHit, len(matches))
	for i, m := range matches {
		out[i] = m.hit
	}
	return out
}

// fileSearchableRune reports whether a key should be typed into the fuzzy
// query: any printable rune, excluding the keys the picker reserves for
// navigation in normal mode (g/G/j/k/h/l and friends).
func isPrintableSearchKey(msg tea.KeyMsg) (string, bool) {
	if msg.Type != tea.KeyRunes && msg.Type != tea.KeySpace {
		return "", false
	}
	s := string(msg.Runes)
	if msg.Type == tea.KeySpace {
		s = " "
	}
	if s == "" {
		return "", false
	}
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return "", false
		}
	}
	return s, true
}
