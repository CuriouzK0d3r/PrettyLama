package ui

import "regexp"

// ANSI helpers shared by rendering and the transcript search.

// ansiRe matches SGR sequences (colors, bold, reverse…) — the only escape
// sequences lipgloss emits into rendered content.
var ansiRe = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// stripANSI removes SGR sequences so column/byte math works on the
// visible text.
func stripANSI(s string) string {
	return ansiRe.ReplaceAllString(s, "")
}
