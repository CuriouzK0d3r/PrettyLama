package ui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

// Mutating agent tools (write_file, edit_file, run_command). Every call is
// approved by the user before it runs; see toolNeedsApproval.

// ---- mutating tools (user-approved) -----------------------------------------

// agentCommandDenyList are substrings that make run_command refuse to run.
// The check is a blunt backstop — the approval prompt is the real gate.
var agentCommandDenyList = []string{
	"rm -rf /", "rm -fr /", "sudo ", "sudo\t",
	"mkfs", "dd if=/dev/", ":(){:|:&};:",
	"shutdown", "reboot", "> /dev/sd", "chmod -r 777 /",
}

func commandDenyReason(cmd string) string {
	low := strings.ToLower(cmd)
	for _, d := range agentCommandDenyList {
		if strings.Contains(low, d) {
			return d
		}
	}
	return ""
}

func writeFileTool(path, content string) toolResult {
	if path == "" {
		return errResult("error: write_file requires 'path' and 'content'")
	}
	full, err := resolveAgentPath(path)
	if err != nil {
		return errResult("error: %s", err)
	}
	before, existed := readIfExists(full)
	if existed && string(before) == content {
		return okResult(fmt.Sprintf("%s already has exactly this content — nothing written.", path))
	}
	if existed && len(before) > 0 {
		return errResult(
			"error: %s exists with different content (%d bytes) — do not overwrite blindly; read it and use edit_file",
			path, len(before),
		)
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return errResult("error: %s", err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		return errResult("error: %s", err)
	}
	return okResult(fmt.Sprintf("Wrote %d bytes to %s.", len(content), path))
}

func editFileTool(path, oldString, newString string) toolResult {
	if path == "" || oldString == "" {
		return errResult("error: edit_file requires 'path', 'old_string' and 'new_string'")
	}
	full, err := resolveAgentPath(path)
	if err != nil {
		return errResult("error: %s", err)
	}
	before, existed := readIfExists(full)
	if !existed {
		return errResult("error: %s does not exist — use write_file to create it", path)
	}
	content := string(before)
	switch n := strings.Count(content, oldString); {
	case n > 1:
		return errResult("error: old_string matches %d places in %s — include more surrounding context so it is unique", n, path)
	case n == 1:
		if err := os.WriteFile(full, []byte(strings.Replace(content, oldString, newString, 1)), 0o644); err != nil {
			return errResult("error: %s", err)
		}
		return okResult(fmt.Sprintf("Edited %s (replaced %d bytes with %d bytes).", path, len(oldString), len(newString)))
	}

	// No exact match: try a deterministic fuzzy resolution. The user still
	// approved the real diff, so a whitespace-only mismatch is safe to fix.
	res, ok := resolveEditRange(content, oldString, newString)
	if !ok {
		return errResult("error: old_string not found in %s — copy it exactly from read_file output (%s)", path, res.Note)
	}
	if err := os.WriteFile(full, []byte(res.NewContent), 0o644); err != nil {
		return errResult("error: %s", err)
	}
	return okResult(fmt.Sprintf("Edited %s via %s.", path, res.Note))
}

// agentEditMinSimilarity is the minimum normalized similarity a line window
// must reach in the fuzzy pass of resolveEditRange.
const agentEditMinSimilarity = 0.8

// editResolution is the outcome of one fuzzy edit-file resolution.
type editResolution struct {
	NewContent string // full file content after the edit
	Note       string // human-readable resolution description
	Exact      bool   // true only for plain string replacement upstream
}

// resolveEditRange locates oldString inside content when an exact match
// failed. Pass 1 compares whitespace-normalized lines (trailing whitespace
// trimmed, internal runs collapsed) and requires a unique window match.
// Pass 2 scores every same-sized window with a small Levenshtein and accepts
// the best above agentEditMinSimilarity (ties keep the earliest window).
// Ambiguous or sub-threshold candidates fail with a note, never a guess.
func resolveEditRange(content, oldString, newString string) (editResolution, bool) {
	fileLines := splitLines(content)
	oldLines := splitLines(oldString)
	n := len(oldLines)
	if n == 0 || n > len(fileLines) {
		return editResolution{Note: "no matching block"}, false
	}

	norm := func(lines []string) []string {
		out := make([]string, len(lines))
		for i, l := range lines {
			out[i] = strings.Join(strings.Fields(l), " ")
		}
		return out
	}
	oldNorm := norm(oldLines)

	// Pass 1: unique whitespace-normalized window.
	var wsHits []int
	for start := 0; start+n <= len(fileLines); start++ {
		if slices.Equal(oldNorm, norm(fileLines[start:start+n])) {
			wsHits = append(wsHits, start)
			if len(wsHits) > 1 {
				return editResolution{Note: "whitespace-normalized match is ambiguous"}, false
			}
		}
	}
	if len(wsHits) == 1 {
		return editResolution{
			NewContent: replaceWindow(fileLines, wsHits[0], n, newString),
			Note:       fmt.Sprintf("whitespace-normalized match (lines %d–%d)", wsHits[0]+1, wsHits[0]+n),
		}, true
	}

	// Pass 2: similarity-scored best window.
	joined := strings.Join(oldNorm, " ")
	best, bestScore := -1, 0.0
	for start := 0; start+n <= len(fileLines); start++ {
		cand := strings.Join(norm(fileLines[start:start+n]), " ")
		score := levenshteinRatio(joined, cand)
		if score > bestScore {
			best, bestScore = start, score
		}
	}
	if best < 0 || bestScore < agentEditMinSimilarity {
		if best >= 0 {
			return editResolution{Note: fmt.Sprintf("closest match (lines %d–%d) is only %d%% similar", best+1, best+n, int(bestScore*100))}, false
		}
		return editResolution{Note: "no matching block"}, false
	}
	return editResolution{
		NewContent: replaceWindow(fileLines, best, n, newString),
		Note:       fmt.Sprintf("nearest match (lines %d–%d, %d%% similar)", best+1, best+n, int(bestScore*100)),
	}, true
}

// replaceWindow swaps n lines starting at start for newString's lines,
// rejoining with the file's newline and keeping a trailing newline.
func replaceWindow(fileLines []string, start, n int, newString string) string {
	newLines := splitLines(newString)
	out := make([]string, 0, len(fileLines)-n+len(newLines))
	out = append(out, fileLines[:start]...)
	out = append(out, newLines...)
	out = append(out, fileLines[start+n:]...)
	return strings.Join(out, "\n") + "\n"
}

// levenshteinRatio returns the similarity of two strings as a 0–1 ratio
// (1 = identical). A capped edit distance keeps long blocks cheap.
func levenshteinRatio(a, b string) float64 {
	if a == b {
		return 1
	}
	ra, rb := []rune(a), []rune(b)
	maxLen := len(ra)
	if len(rb) > maxLen {
		maxLen = len(rb)
	}
	if maxLen == 0 {
		return 1
	}
	prev := make([]int, len(rb)+1)
	curr := make([]int, len(rb)+1)
	for j := 0; j <= len(rb); j++ {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		curr[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			m := prev[j] + 1
			if curr[j-1]+1 < m {
				m = curr[j-1] + 1
			}
			if prev[j-1]+cost < m {
				m = prev[j-1] + cost
			}
			curr[j] = m
		}
		prev, curr = curr, prev
	}
	return 1 - float64(prev[len(rb)])/float64(maxLen)
}

// runCommandTool shells the command out, capped at the given timeout (or
// agentCommandTimeout when none is passed). The optional override keeps
// test call sites simple while letting the App honor its /agent timeout.
func runCommandTool(command string, timeout ...time.Duration) toolResult {
	command = strings.TrimSpace(command)
	if command == "" {
		return errResult("error: run_command requires a 'command' argument")
	}
	if reason := commandDenyReason(command); reason != "" {
		return errResult("error: command refused — matches deny-list entry %q", reason)
	}
	wd, err := os.Getwd()
	if err != nil {
		return errResult("error: %s", err)
	}
	shell, flag := "sh", "-c"
	if runtime.GOOS == "windows" {
		shell, flag = "cmd", "/c"
	}
	to := agentCommandTimeout
	if len(timeout) > 0 && timeout[0] > 0 {
		to = timeout[0]
	}
	ctx, cancel := context.WithTimeout(context.Background(), to)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, flag, command)
	cmd.Dir = wd
	killProcessTreeOnCancel(cmd)
	// backstop: once the command is killed, stop waiting for its output
	// pipes after a short grace even if some descendant still holds them
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.CombinedOutput()
	if len(out) > agentCommandOutputLimit {
		out = append(out[:agentCommandOutputLimit], []byte("\n…(output truncated)")...)
	}
	status := ""
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			// the timeout's kill signal surfaces as ExitError exit -1 —
			// check the deadline first so it reads "timed out", not "exit -1"
			status = " (timed out after " + to.String() + ")"
		} else if exitErr, ok := err.(*exec.ExitError); ok {
			status = fmt.Sprintf(" (exit %d)", exitErr.ExitCode())
		} else {
			return errResult("error: %s", err)
		}
	}
	body := strings.TrimRight(string(out), "\n")
	if body == "" {
		body = "(no output)"
	}
	return okResult(body + status)
}

// readIfExists reads a file, reporting whether it existed. Missing files are
// not an error — callers use this for both snapshots and dry-runs.
func readIfExists(path string) ([]byte, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	return data, true
}
