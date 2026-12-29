package ui

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Git agent tools. Read-only commands run with fixed flag lists; git_add,
// git_commit and git_push are mutating and pass the approval gate.

// ---- git tools (read-only, fixed flag lists) --------------------------------

func gitTool(args []string) toolResult {
	wd, err := os.Getwd()
	if err != nil {
		return errResult("error: %s", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	full := append([]string{"-C", wd, "--no-pager"}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	if err := cmd.Run(); err != nil {
		out := strings.TrimSpace(buf.String())
		if strings.Contains(out, "not a git repository") {
			return errResult("error: not a git repository")
		}
		if out != "" {
			return errResult("error: %s", out)
		}
		return errResult("error: %s", err)
	}
	out := buf.String()
	if strings.TrimSpace(out) == "" {
		return okResult("(no output — nothing to report)")
	}
	if len(out) > agentDiffOutputLimit {
		out = out[:agentDiffOutputLimit] + "\n…(truncated)"
	}
	return okResult(out)
}

// isGitRefSafe reports whether ref uses only the characters a git_show ref
// may contain: hashes, branch and tag names, HEAD with ~/^ ancestry
// suffixes. Anything else (spaces, dashes, semicolons, quotes) is rejected
// so the ref can never smuggle in another flag or argument.
func isGitRefSafe(ref string) bool {
	if ref == "" || len(ref) > 200 {
		return false
	}
	if strings.HasPrefix(ref, "-") {
		return false
	}
	for _, r := range ref {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '_' || r == '-' || r == '.' || r == '/' || r == '~' || r == '^':
		default:
			return false
		}
	}
	// ".." builds ranges; "~" chains plus a digit are fine but a leading
	// tilde/caret or an empty segment is not.
	if strings.Contains(ref, "..") || strings.HasPrefix(ref, "~") || strings.HasPrefix(ref, "^") {
		return false
	}
	return true
}

// gitShowTool shows one commit's metadata and diff. The ref is validated
// against a strict character class and passed as one value of a fixed
// two-element argument list, so it cannot alter the command shape.
func gitShowTool(ref string) toolResult {
	ref = strings.TrimSpace(ref)
	if !isGitRefSafe(ref) {
		return errResult("error: git_show ref must be a commit hash, branch or tag (got %q)", ref)
	}
	return gitTool([]string{"show", "--stat", "--patch", "--format=medium", ref})
}

// gitAddTool stages paths for the next commit. Every path is validated
// through the path jail (except ".", meaning everything); nothing else about
// the command can vary.
func gitAddTool(paths []string) toolResult {
	if len(paths) == 0 {
		return errResult("error: git_add requires at least one path — use '.' to stage everything")
	}
	argv := []string{"add", "--"}
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" {
			return errResult("error: git_add got an empty path")
		}
		if p != "." {
			if _, err := resolveAgentPath(p); err != nil {
				return errResult("error: %s", err)
			}
		}
		argv = append(argv, p)
	}
	res := gitTool(argv)
	if res.IsErr {
		return res
	}
	// Report what actually got staged so the model can react.
	status := gitTool([]string{"status", "--short"})
	if status.IsErr {
		return okResult("staged (status unavailable: " + status.Output + ")")
	}
	staged := []string{}
	for _, line := range strings.Split(status.Output, "\n") {
		if strings.HasPrefix(line, "M") || strings.HasPrefix(line, "A") ||
			strings.HasPrefix(line, "D") || strings.HasPrefix(line, "R") {
			staged = append(staged, strings.TrimSpace(line))
		}
	}
	if len(staged) == 0 {
		return okResult("nothing staged — the pathspec matched no changes (already committed?)\n\n" + status.Output)
	}
	return okResult(fmt.Sprintf("Staged %d entr%s:\n%s", len(staged), pluralize(len(staged)), strings.Join(staged, "\n")))
}

// pluralize returns "y"/"ies" pluralization for entry/entries.
func pluralize(n int) string {
	if n == 1 {
		return "y"
	}
	return "ies"
}

// agentGitCommitMaxLen caps the commit message size fed to git.
const agentGitCommitMaxLen = 4 * 1024

// gitCommitTool commits the staged changes. It never stages anything itself
// and never passes --no-verify; hooks run. An empty staged index is
// detected up front so the model gets a useful "nothing to commit" instead
// of a git error.
func gitCommitTool(message string) toolResult {
	message = strings.TrimSpace(message)
	if message == "" {
		return errResult("error: git_commit requires a commit message")
	}
	if len(message) > agentGitCommitMaxLen {
		return errResult("error: commit message is %d bytes — keep it under %d", len(message), agentGitCommitMaxLen)
	}
	// Staged-anything probe: `git diff --cached --quiet` exits 0 when the
	// index matches HEAD (nothing staged), 1 when there are staged changes.
	if status := gitQuiet([]string{"diff", "--cached", "--quiet"}); status == quietSuccess {
		return errResult("error: nothing is staged — call git_add first (check git_status to confirm your edits)")
	}
	return gitTool([]string{"commit", "-m", message})
}

const (
	quietSuccess = 0 // command ran, condition true ("no staged changes")
	quietFailure = 1 // command ran, condition false ("staged changes exist")
)

// gitQuiet runs a git command, discarding output, and returns 0 when the
// command exited 0, 1 for any other outcome (nonzero exit, spawn failure).
// Used for --quiet probes where the exit code IS the answer.
func gitQuiet(args []string) int {
	wd, err := os.Getwd()
	if err != nil {
		return 1
	}
	full := append([]string{"-C", wd, "--no-pager"}, args...)
	cmd := exec.Command("git", full...)
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Run(); err != nil {
		return 1
	}
	return 0
}

// gitPushTool pushes the current (or named) branch to the given remote.
// The remote and branch names are validated like refs, so no flag can be
// smuggled into the fixed argument list — force pushes are impossible by
// construction.
func gitPushTool(remote, branch string) toolResult {
	remote = strings.TrimSpace(remote)
	branch = strings.TrimSpace(branch)
	if remote == "" {
		remote = "origin"
	}
	if !isGitRefSafe(remote) || strings.ContainsAny(remote, "~^") {
		return errResult("error: git_push remote must be a plain name (got %q)", remote)
	}
	if branch != "" && !isGitRefSafe(branch) {
		return errResult("error: git_push branch must be a plain branch name (got %q); force pushes are not supported — ask the user to run one manually", branch)
	}
	argv := []string{"push"}
	if branch != "" {
		argv = append(argv, remote, branch)
	}
	res := gitTool(argv)
	if !res.IsErr && strings.TrimSpace(res.Output) == "(no output — nothing to report)" {
		return okResult("pushed (no output)")
	}
	return res
}
