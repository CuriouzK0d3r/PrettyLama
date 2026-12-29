package ui

import (
	"fmt"
	"strings"
)

// renderUnifiedDiff draws a compact line-based diff between old and new
// content for approval cards and undo notices. It's a simplified LCS-free
// diff: lines removed from old show as -, lines added in new show as +,
// with leading/trailing context trimmed to keep cards small.
func renderUnifiedDiff(oldContent, newContent string) string {
	oldLines := splitLines(oldContent)
	newLines := splitLines(newContent)

	// Trim the common prefix/suffix so the diff shows only what changed.
	start := 0
	for start < len(oldLines) && start < len(newLines) && oldLines[start] == newLines[start] {
		start++
	}
	endOld, endNew := len(oldLines), len(newLines)
	for endOld > start && endNew > start && oldLines[endOld-1] == newLines[endNew-1] {
		endOld--
		endNew--
	}

	var sb strings.Builder
	if start > 0 {
		fmt.Fprintf(&sb, "@@ line %d @@\n", start+1)
	} else {
		sb.WriteString("@@ new file @@\n")
	}

	const maxShown = 40
	shown := 0
	for i := start; i < endOld && shown < maxShown; i++ {
		fmt.Fprintf(&sb, "-%s\n", oldLines[i])
		shown++
	}
	for i := start; i < endNew && shown < maxShown; i++ {
		// A removed line immediately replaced by an identical added line
		// would be noise; the prefix/suffix trim already handled the common
		// case, so anything here is a real change.
		fmt.Fprintf(&sb, "+%s\n", newLines[i])
		shown++
	}
	if shown >= maxShown {
		sb.WriteString("… (diff truncated)\n")
	}
	return strings.TrimSuffix(sb.String(), "\n")
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = strings.TrimRight(l, "\r")
	}
	return out
}
