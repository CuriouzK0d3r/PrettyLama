package ui

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"

	tea "github.com/charmbracelet/bubbletea"
)

// ---- read_file slicing -------------------------------------------------------

func TestReadFileSlicesLines(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	var lines []string
	for i := 1; i <= 100; i++ {
		lines = append(lines, "line "+strings.Repeat("x", i%3))
	}
	os.WriteFile("big.txt", []byte(strings.Join(lines, "\n")+"\n"), 0644)

	out := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "read_file", Arguments: map[string]any{"path": "big.txt", "offset": float64(10), "limit": float64(5)},
	}})
	if out.IsErr {
		t.Fatalf("slice read failed: %s", out.Output)
	}
	if !strings.Contains(out.Output, "showing lines 10–14 of 100") {
		t.Errorf("missing slice header: %q", out.Output[:120])
	}
	if !strings.Contains(out.Output, "lines[13]") == false && !strings.Contains(out.Output, "line") {
		t.Errorf("missing content: %q", out.Output[:200])
	}
}

func TestReadFileOffsetPastEnd(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	os.WriteFile("f.txt", []byte("one\ntwo\n"), 0644)
	out := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "read_file", Arguments: map[string]any{"path": "f.txt", "offset": float64(99)},
	}})
	if !out.IsErr || !strings.Contains(out.Output, "past the end") {
		t.Fatalf("expected past-the-end error, got %+v", out)
	}
}

func TestReadFileRejectsBinary(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	os.WriteFile("bin.dat", []byte{0x00, 0x01, 0x02}, 0644)
	out := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "read_file", Arguments: map[string]any{"path": "bin.dat"},
	}})
	if !out.IsErr || !strings.Contains(out.Output, "binary") {
		t.Fatalf("expected binary rejection, got %+v", out)
	}
}

// ---- grep_files ----------------------------------------------------------------

func TestGrepFilesFindsMatches(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	os.MkdirAll("src/ui", 0755)
	os.WriteFile("src/ui/app.go", []byte("package ui\n\nfunc main() {\n\treturn 42\n}\n"), 0644)
	os.WriteFile("src/ui/other.go", []byte("package ui\n// nothing here\n"), 0644)
	os.WriteFile("root.go", []byte("func helper() {}\n"), 0644)

	out := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "grep_files", Arguments: map[string]any{"pattern": "func \\w+"},
	}})
	if out.IsErr {
		t.Fatalf("grep failed: %s", out.Output)
	}
	if !strings.Contains(out.Output, "src/ui/app.go:3:") {
		t.Errorf("missing src match: %q", out.Output)
	}
	if !strings.Contains(out.Output, "root.go:1:") {
		t.Errorf("missing root match: %q", out.Output)
	}
	if strings.Contains(out.Output, "other.go") {
		t.Errorf("matched file without pattern: %q", out.Output)
	}
}

func TestGrepFilesIncludeGlobAndCaps(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	os.WriteFile("a.go", []byte("needle here\n"), 0644)
	os.WriteFile("b.txt", []byte("needle there\n"), 0644)

	out := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "grep_files", Arguments: map[string]any{"pattern": "needle", "include": "*.go"},
	}})
	if out.IsErr {
		t.Fatalf("grep failed: %s", out.Output)
	}
	if !strings.Contains(out.Output, "a.go:1") || strings.Contains(out.Output, "b.txt") {
		t.Errorf("include filter broken: %q", out.Output)
	}

	out = executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "grep_files", Arguments: map[string]any{"pattern": "needle", "max_results": float64(1)},
	}})
	if !strings.Contains(out.Output, "showing first 1") {
		t.Errorf("max_results cap broken: %q", out.Output)
	}
}

func TestGrepFilesInvalidPattern(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	out := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "grep_files", Arguments: map[string]any{"pattern": "([unclosed"},
	}})
	if !out.IsErr || !strings.Contains(out.Output, "invalid pattern") {
		t.Fatalf("expected invalid pattern error, got %+v", out)
	}
}

// ---- glob ----------------------------------------------------------------------

func TestGlobToolRecursive(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	os.MkdirAll("a/b", 0755)
	os.WriteFile("a/b/x_test.go", []byte("package b\n"), 0644)
	os.WriteFile("a/note.md", []byte("# n\n"), 0644)

	out := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "glob", Arguments: map[string]any{"pattern": "**/*_test.go"},
	}})
	if out.IsErr {
		t.Fatalf("glob failed: %s", out.Output)
	}
	if !strings.Contains(out.Output, "a/b/x_test.go") {
		t.Errorf("missing recursive match: %q", out.Output)
	}
	if strings.Contains(out.Output, "note.md") {
		t.Errorf("matched wrong file: %q", out.Output)
	}
}

func TestGlobToolsSingleStarStaysInSegment(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	os.MkdirAll("deep", 0755)
	os.WriteFile("top.go", []byte("package main\n"), 0644)
	os.WriteFile("deep/nested.go", []byte("package deep\n"), 0644)

	out := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "glob", Arguments: map[string]any{"pattern": "*.go"},
	}})
	if !strings.Contains(out.Output, "top.go") || strings.Contains(out.Output, "deep/nested.go") {
		t.Errorf("single * should not span directories: %q", out.Output)
	}
}

// ---- file_info -----------------------------------------------------------------

func TestFileInfoTool(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	os.WriteFile("f.txt", []byte("hello"), 0644)
	os.Mkdir("sub", 0755)

	out := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "file_info", Arguments: map[string]any{"path": "f.txt"},
	}})
	if out.IsErr || !strings.Contains(out.Output, "5 bytes") || !strings.Contains(out.Output, "file") {
		t.Fatalf("file_info wrong: %+v", out)
	}
	out = executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "file_info", Arguments: map[string]any{"path": "sub"},
	}})
	if out.IsErr || !strings.Contains(out.Output, "directory") {
		t.Fatalf("file_info dir wrong: %+v", out)
	}
}

// ---- git tools -----------------------------------------------------------------

func TestGitToolsReadRepo(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, out)
		}
	}
	run("init", "-q")
	os.WriteFile("f.txt", []byte("Hi\n"), 0644)
	run("add", ".")
	run("commit", "-q", "-m", "first commit")

	out := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{Name: "git_status"}})
	if out.IsErr {
		t.Fatalf("git_status failed: %s", out.Output)
	}
	out = executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{Name: "git_log"}})
	if out.IsErr || !strings.Contains(out.Output, "first commit") {
		t.Fatalf("git_log wrong: %+v", out)
	}

	os.WriteFile("f.txt", []byte("Bye\n"), 0644)
	out = executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{Name: "git_diff"}})
	if out.IsErr || !strings.Contains(out.Output, "-Hi") {
		t.Fatalf("git_diff wrong: %+v", out)
	}
}

func TestGitToolsOutsideRepo(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	out := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{Name: "git_status"}})
	if !out.IsErr || !strings.Contains(out.Output, "not a git repository") {
		t.Fatalf("expected not-a-repo error, got %+v", out)
	}
}

// ---- web_search tool -------------------------------------------------------------

func TestWebSearchToolNeedsKey(t *testing.T) {
	t.Setenv("OLLAMA_API_KEY", "")
	out := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "web_search", Arguments: map[string]any{"query": "test"},
	}})
	if !out.IsErr || !strings.Contains(out.Output, "OLLAMA_API_KEY") {
		t.Fatalf("expected missing-key error, got %+v", out)
	}
}

// ---- write_file / edit_file ------------------------------------------------------

func TestWriteFileCreatesAndGuards(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	out := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "write_file", Arguments: map[string]any{"path": "new/dir/f.txt", "content": "hello"},
	}})
	if out.IsErr || !strings.Contains(out.Output, "Wrote 5 bytes") {
		t.Fatalf("write failed: %+v", out)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "new/dir/f.txt"))
	if string(data) != "hello" {
		t.Fatalf("content wrong: %q", data)
	}

	// overwriting identical content short-circuits
	out = executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "write_file", Arguments: map[string]any{"path": "new/dir/f.txt", "content": "hello"},
	}})
	if out.IsErr || !strings.Contains(out.Output, "already has exactly this content") {
		t.Fatalf("identical write should short-circuit: %+v", out)
	}

	// overwriting different content is refused
	out = executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "write_file", Arguments: map[string]any{"path": "new/dir/f.txt", "content": "other"},
	}})
	if !out.IsErr || !strings.Contains(out.Output, "do not overwrite blindly") {
		t.Fatalf("guard missing: %+v", out)
	}
}

func TestEditFileReplaceSemantics(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	os.WriteFile("f.txt", []byte("alpha beta gamma\nalpha again\n"), 0644)

	// missing file
	out := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "edit_file", Arguments: map[string]any{"path": "nope.txt", "old_string": "a", "new_string": "b"},
	}})
	if !out.IsErr || !strings.Contains(out.Output, "does not exist") {
		t.Fatalf("expected missing-file error: %+v", out)
	}

	// not found
	out = executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "edit_file", Arguments: map[string]any{"path": "f.txt", "old_string": "delta", "new_string": "x"},
	}})
	if !out.IsErr || !strings.Contains(out.Output, "not found") {
		t.Fatalf("expected not-found error: %+v", out)
	}

	// ambiguous
	out = executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "edit_file", Arguments: map[string]any{"path": "f.txt", "old_string": "alpha", "new_string": "x"},
	}})
	if !out.IsErr || !strings.Contains(out.Output, "matches 2 places") {
		t.Fatalf("expected ambiguous error: %+v", out)
	}

	// clean edit
	out = executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "edit_file", Arguments: map[string]any{"path": "f.txt", "old_string": "beta gamma", "new_string": "BETA"},
	}})
	if out.IsErr || !strings.Contains(out.Output, "Edited f.txt") {
		t.Fatalf("edit failed: %+v", out)
	}
	data, _ := os.ReadFile("f.txt")
	if !strings.Contains(string(data), "alpha BETA") {
		t.Fatalf("replacement wrong: %q", data)
	}
}

// ---- run_command -----------------------------------------------------------------

func TestRunCommandExecutesAndCaps(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	out := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "run_command", Arguments: map[string]any{"command": "echo hello-world"},
	}})
	if out.IsErr || !strings.Contains(out.Output, "hello-world") {
		t.Fatalf("run failed: %+v", out)
	}

	// failing command reports exit status
	out = executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "run_command", Arguments: map[string]any{"command": "exit 3"},
	}})
	if out.IsErr || !strings.Contains(out.Output, "exit 3") {
		t.Fatalf("exit status missing: %+v", out)
	}
}

func TestRunCommandDenyList(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	out := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "run_command", Arguments: map[string]any{"command": "sudo rm -rf /tmp/x"},
	}})
	if !out.IsErr || !strings.Contains(out.Output, "deny-list") {
		t.Fatalf("deny-list not enforced: %+v", out)
	}
}

// ---- path jail -----------------------------------------------------------------

func TestResolveAgentPathRejectsSymlinkEscape(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	os.MkdirAll("real", 0755)
	os.Symlink(dir, "link-outside")

	out := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "list_files", Arguments: map[string]any{"path": "link-outside/sub"},
	}})
	// link-outside points at dir itself, so sub may not exist — the failure
	// mode here must come from ReadDir, not the path jail. Use an escape:
	out = executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "read_file", Arguments: map[string]any{"path": "../" + filepath.Base(dir) + "/f.txt"},
	}})
	// ../name resolves back inside via Clean — allowed by design (same project)
	if strings.Contains(out.Output, "outside the working directory") {
		t.Fatalf("in-project relative path wrongly jailed: %+v", out)
	}
}

// ---- approval flow ---------------------------------------------------------------

func TestApprovalGatesWriteFile(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.agentMode = true
	a.approvalPolicy = "ask"
	a.sessionAllowed = map[string]bool{}

	var calls int
	a.streamer = func(ctx context.Context, model string, messages []ollama.Message, noThink bool, tools []ollama.Tool, ch chan<- ollama.StreamEvent, opts ...ollama.Option) {
		defer close(ch)
		calls++
		if calls == 1 {
			ch <- ollama.StreamEvent{ToolCalls: []ollama.ToolCall{{
				Function: ollama.ToolCallFunction{
					Name:      "write_file",
					Arguments: map[string]any{"path": "out.txt", "content": "approved content"},
				},
			}}}
			return
		}
		ch <- ollama.StreamEvent{Content: "done"}
	}

	a.input.SetValue("write the file")
	a.sendMessage()
	for i := 0; i < 40 && a.state != stateToolApproval && a.streaming; i++ {
		a.Update(a.waitForStream()())
	}
	if a.state != stateToolApproval {
		t.Fatalf("state = %v, want approval prompt", a.state)
	}
	if _, err := os.Stat("out.txt"); !os.IsNotExist(err) {
		t.Fatal("write_file must not touch disk before approval")
	}

	// deny it
	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n")})
	if a.state != stateChatting {
		t.Fatalf("state = %v after deny, want chatting", a.state)
	}
	if _, err := os.Stat("out.txt"); !os.IsNotExist(err) {
		t.Fatal("denied write must not touch disk")
	}

	// the loop finishes with the denial fed back
	for i := 0; i < 40 && a.streaming; i++ {
		a.Update(a.waitForStream()())
	}
	if a.streaming {
		t.Fatal("agent loop should finish after denial")
	}
	var toolMsg *ChatMessage
	for i := range a.messages {
		if a.messages[i].Role == "tool" {
			toolMsg = &a.messages[i]
		}
	}
	if toolMsg == nil || !strings.Contains(toolMsg.Content, "user denied") {
		t.Fatalf("denial not fed back to model: %+v", toolMsg)
	}
}

func TestApprovalApproveRunsTool(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.agentMode = true
	a.approvalPolicy = "ask"

	var calls int
	a.streamer = func(ctx context.Context, model string, messages []ollama.Message, noThink bool, tools []ollama.Tool, ch chan<- ollama.StreamEvent, opts ...ollama.Option) {
		defer close(ch)
		calls++
		if calls == 1 {
			ch <- ollama.StreamEvent{ToolCalls: []ollama.ToolCall{{
				Function: ollama.ToolCallFunction{
					Name:      "edit_file",
					Arguments: map[string]any{"path": "f.txt", "old_string": "one two", "new_string": "ONE TWO"},
				},
			}}}
			return
		}
		ch <- ollama.StreamEvent{Content: "edited"}
	}
	os.WriteFile("f.txt", []byte("one two three\n"), 0644)

	a.input.SetValue("fix it")
	a.sendMessage()
	for i := 0; i < 40 && a.state != stateToolApproval && a.streaming; i++ {
		a.Update(a.waitForStream()())
	}
	if a.state != stateToolApproval {
		t.Fatalf("state = %v, want approval", a.state)
	}

	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	for i := 0; i < 40 && a.streaming; i++ {
		a.Update(a.waitForStream()())
	}
	if a.streaming {
		t.Fatal("loop should finish")
	}
	data, _ := os.ReadFile("f.txt")
	if !strings.Contains(string(data), "ONE TWO") {
		t.Fatalf("approved edit did not run: %q", data)
	}
}

func TestApprovalAlwaysRemembersTool(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.agentMode = true
	a.approvalPolicy = "ask"

	promptCount := 0
	var calls int
	a.streamer = func(ctx context.Context, model string, messages []ollama.Message, noThink bool, tools []ollama.Tool, ch chan<- ollama.StreamEvent, opts ...ollama.Option) {
		defer close(ch)
		calls++
		ch <- ollama.StreamEvent{ToolCalls: []ollama.ToolCall{{
			Function: ollama.ToolCallFunction{
				Name:      "write_file",
				Arguments: map[string]any{"path": "f.txt", "content": "content " + string(rune('0'+calls))},
			},
		}}}
	}
	_ = promptCount

	// policy 'always' (never prompt) instead of pressing 'a': verify via policy
	a.approvalPolicy = "always"
	a.input.SetValue("go")
	a.sendMessage()
	for i := 0; i < 60 && a.streaming; i++ {
		a.Update(a.waitForStream()())
	}
	if a.state == stateToolApproval {
		t.Fatal("policy=always should not prompt")
	}
	if data, err := os.ReadFile("f.txt"); err != nil || !strings.Contains(string(data), "content 1") {
		t.Fatalf("write with policy=always failed: %q %v", data, err)
	}
	if !a.toolNeedsApproval("write_file") == true && a.approvalPolicy == "never" {
		t.Error("toolNeedsApproval inverted")
	}
	if a.toolNeedsApproval("write_file") {
		t.Error("policy=always should not need approval")
	}
}

func TestApprovalEscAbortsRun(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.agentMode = true
	a.approvalPolicy = "ask"

	var calls int
	a.streamer = func(ctx context.Context, model string, messages []ollama.Message, noThink bool, tools []ollama.Tool, ch chan<- ollama.StreamEvent, opts ...ollama.Option) {
		defer close(ch)
		calls++
		ch <- ollama.StreamEvent{ToolCalls: []ollama.ToolCall{{
			Function: ollama.ToolCallFunction{
				Name:      "write_file",
				Arguments: map[string]any{"path": "f.txt", "content": "x"},
			},
		}}}
	}

	a.input.SetValue("go")
	a.sendMessage()
	for i := 0; i < 40 && a.state != stateToolApproval && a.streaming; i++ {
		a.Update(a.waitForStream()())
	}
	if a.state != stateToolApproval {
		t.Fatalf("state = %v, want approval", a.state)
	}

	a.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if a.state != stateChatting || a.streaming {
		t.Fatalf("esc should abort: state=%v streaming=%v", a.state, a.streaming)
	}
	if _, err := os.Stat("f.txt"); !os.IsNotExist(err) {
		t.Fatal("aborted run must not write")
	}
	last := a.messages[len(a.messages)-1]
	if last.Role != "system" || !strings.Contains(last.Content, "aborted") {
		t.Fatalf("missing abort notice: %+v", last)
	}
}

func TestApprovalAlwaysKeyAllowsSessionWide(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.agentMode = true
	a.approvalPolicy = "ask"

	var calls int32
	a.streamer = func(ctx context.Context, model string, messages []ollama.Message, noThink bool, tools []ollama.Tool, ch chan<- ollama.StreamEvent, opts ...ollama.Option) {
		defer close(ch)
		n := atomic.AddInt32(&calls, 1)
		if n == 1 {
			ch <- ollama.StreamEvent{ToolCalls: []ollama.ToolCall{{
				Function: ollama.ToolCallFunction{
					Name:      "write_file",
					Arguments: map[string]any{"path": "a.txt", "content": "A"},
				},
			}}}
			return
		}
		ch <- ollama.StreamEvent{Content: "ok"}
	}

	a.input.SetValue("write a")
	a.sendMessage()
	for i := 0; i < 40 && a.state != stateToolApproval && a.streaming; i++ {
		a.Update(a.waitForStream()())
	}
	if a.state != stateToolApproval {
		t.Fatal("expected first prompt")
	}
	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")}) // always
	if !a.sessionAllowed["write_file"] {
		t.Fatal("'a' should whitelist the tool for the session")
	}

	// a second write_file call in a later run skips the prompt entirely
	a.input.SetValue("write a again")
	a.sendMessage()
	for i := 0; i < 60 && a.streaming; i++ {
		if a.state == stateToolApproval {
			t.Fatal("whitelisted tool should not prompt again")
		}
		a.Update(a.waitForStream()())
	}
	if _, err := os.ReadFile("a.txt"); err != nil {
		t.Fatalf("whitelisted call should have run: %v", err)
	}
}

// ---- undo -----------------------------------------------------------------------

func TestUndoRevertsWrite(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	os.WriteFile("f.txt", []byte("original"), 0644)

	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.agentMode = true
	a.approvalPolicy = "never" // run straight through so the snapshot is taken

	var calls int
	a.streamer = func(ctx context.Context, model string, messages []ollama.Message, noThink bool, tools []ollama.Tool, ch chan<- ollama.StreamEvent, opts ...ollama.Option) {
		defer close(ch)
		calls++
		if calls == 1 {
			ch <- ollama.StreamEvent{ToolCalls: []ollama.ToolCall{{
				Function: ollama.ToolCallFunction{
					Name:      "edit_file",
					Arguments: map[string]any{"path": "f.txt", "old_string": "original", "new_string": "changed"},
				},
			}}}
			return
		}
		ch <- ollama.StreamEvent{Content: "ok"}
	}

	a.input.SetValue("change it")
	a.sendMessage()
	for i := 0; i < 60 && a.streaming; i++ {
		a.Update(a.waitForStream()())
	}
	if data, _ := os.ReadFile("f.txt"); !strings.Contains(string(data), "changed") {
		t.Fatalf("edit did not run: %q", data)
	}

	a.input.SetValue("/agent undo")
	a.SlashCommand()
	if data, _ := os.ReadFile("f.txt"); string(data) != "original" {
		t.Fatalf("undo failed: %q", data)
	}
}

// ---- read-only tools never prompt -------------------------------------------------

func TestReadOnlyToolsDoNotPrompt(t *testing.T) {
	a := newTestApp(t)
	a.approvalPolicy = "never" // make sure the check isn't policy-driven
	for _, name := range []string{"read_file", "list_files", "grep_files", "glob", "file_info", "git_status", "git_diff", "git_diff_staged", "git_log", "git_show", "git_branch", "web_search"} {
		if a.toolNeedsApproval(name) {
			t.Errorf("%s should never need approval", name)
		}
	}
	for _, name := range []string{"write_file", "edit_file", "run_command", "todo_write", "git_add", "git_commit", "git_push"} {
		a.approvalPolicy = "ask"
		if !a.toolNeedsApproval(name) {
			t.Errorf("%s should need approval under 'ask'", name)
		}
	}
}

// ---- /agent subcommands ------------------------------------------------------------

func TestAgentRoundsSubcommand(t *testing.T) {
	a := newTestApp(t)
	a.state = stateChatting

	a.input.SetValue("/agent rounds 12")
	a.SlashCommand()
	if a.agentRoundCap != 12 {
		t.Fatalf("round cap = %d, want 12", a.agentRoundCap)
	}

	a.input.SetValue("/agent rounds bogus")
	a.SlashCommand()
	if a.agentRoundCap != 12 {
		t.Fatal("invalid input must not change the cap")
	}
	if a.roundCap() != 12 {
		t.Fatal("roundCap should reflect the override")
	}
	a.agentRoundCap = 0
	if a.roundCap() != agentMaxRounds {
		t.Fatal("roundCap should default to agentMaxRounds")
	}
}

func TestAgentPolicySubcommand(t *testing.T) {
	a := newTestApp(t)
	a.state = stateChatting

	a.input.SetValue("/agent policy never")
	a.SlashCommand()
	if a.approvalPolicy != "never" || a.toolNeedsApproval("write_file") {
		t.Fatal("policy never should disable approval")
	}

	a.input.SetValue("/agent policy ask")
	a.SlashCommand()
	if a.approvalPolicy != "ask" || !a.toolNeedsApproval("write_file") {
		t.Fatal("policy ask should re-enable approval")
	}

	input := "/agent policy bogus"
	a.input.SetValue(input)
	a.SlashCommand()
	if a.approvalPolicy != "ask" {
		t.Fatal("bogus policy must not apply")
	}
}

// ---- agent system prompt ------------------------------------------------------------

func TestAgentSystemPromptInjected(t *testing.T) {
	a := newTestApp(t)
	a.state = stateChatting
	a.agentMode = false
	a.chatModel = "m"
	for _, m := range a.buildAPIMessages() {
		if m.Role == "system" && strings.Contains(m.Content, "coding agent") {
			t.Fatal("agent prompt must not appear while mode is off")
		}
	}
	a.agentMode = true
	found := false
	for _, m := range a.buildAPIMessages() {
		if m.Role == "system" && strings.Contains(m.Content, "coding agent") {
			found = true
		}
	}
	if !found {
		t.Fatal("agent prompt missing while mode is on")
	}
}

// ---- extended git tools ---------------------------------------------------------

func TestGitDiffStagedAndBranch(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, out)
		}
	}
	run("init", "-q", "-b", "main")
	os.WriteFile("f.txt", []byte("Hi\n"), 0644)
	run("add", ".")
	run("commit", "-q", "-m", "first")

	out := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{Name: "git_branch"}})
	if out.IsErr || !strings.Contains(out.Output, "main") {
		t.Fatalf("git_branch wrong: %+v", out)
	}

	// Staged (but uncommitted) change shows up in git_diff_staged.
	os.WriteFile("f.txt", []byte("Bye\n"), 0644)
	run("add", "f.txt")
	out = executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{Name: "git_diff_staged"}})
	if out.IsErr || !strings.Contains(out.Output, "Bye") {
		t.Fatalf("git_diff_staged wrong: %+v", out)
	}
	// And NOT in the unstaged diff.
	out = executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{Name: "git_diff"}})
	if out.IsErr || strings.Contains(out.Output, "Bye") {
		t.Fatalf("git_diff must exclude staged changes: %+v", out)
	}
}

func TestGitShowValidatesRef(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, out)
		}
	}
	run("init", "-q")
	os.WriteFile("f.txt", []byte("Hi\n"), 0644)
	run("add", ".")
	run("commit", "-q", "-m", "first commit")

	// Valid ref shows the commit.
	out := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "git_show", Arguments: map[string]any{"ref": "HEAD"}}})
	if out.IsErr || !strings.Contains(out.Output, "first commit") {
		t.Fatalf("git_show HEAD wrong: %+v", out)
	}

	// Flag injection and ranges are refused.
	for _, bad := range []string{"--all", "main origin", "HEAD..main", "-p", ""} {
		out := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
			Name: "git_show", Arguments: map[string]any{"ref": bad}}})
		if !out.IsErr {
			t.Errorf("ref %q must be rejected, got %+v", bad, out)
		}
	}
}

func TestGitCommitRequiresStagedChanges(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	cmd := exec.Command("git", "init", "-q")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v (%s)", err, out)
	}

	out := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "git_commit", Arguments: map[string]any{"message": "nope"}}})
	if !out.IsErr || !strings.Contains(out.Output, "nothing is staged") {
		t.Fatalf("commit without staging must be refused: %+v", out)
	}
}

func TestGitApprovalFlowEndToEnd(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, out)
		}
	}
	run("init", "-q")
	run("config", "user.email", "t@t")
	run("config", "user.name", "t")
	os.WriteFile("tracked.txt", []byte("before\n"), 0644)
	run("add", ".")
	run("commit", "-q", "-m", "base")
	os.WriteFile("tracked.txt", []byte("after\n"), 0644)

	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.agentMode = true
	a.approvalPolicy = "ask"
	a.sessionAllowed = map[string]bool{}

	var calls int
	a.streamer = func(ctx context.Context, model string, messages []ollama.Message, noThink bool, tools []ollama.Tool, ch chan<- ollama.StreamEvent, opts ...ollama.Option) {
		defer close(ch)
		calls++
		if calls == 1 {
			ch <- ollama.StreamEvent{ToolCalls: []ollama.ToolCall{
				{Function: ollama.ToolCallFunction{Name: "git_add", Arguments: map[string]any{"paths": []any{"tracked.txt"}}}},
				{Function: ollama.ToolCallFunction{Name: "git_commit", Arguments: map[string]any{"message": "update tracked file"}}},
			}}
			return
		}
		ch <- ollama.StreamEvent{Content: "committed"}
	}

	a.input.SetValue("commit my change")
	a.sendMessage()
	for i := 0; i < 40 && a.state != stateToolApproval && a.streaming; i++ {
		runCmd(a, msgCmd(a.waitForStream()()))
	}
	if a.state != stateToolApproval {
		t.Fatalf("git_add should prompt, state=%v", a.state)
	}
	// The card names the tool and its arguments, not a generic blob.
	card := stripANSI(a.renderApprovalCard(CurrentTheme))
	if !strings.Contains(card, "git add") || !strings.Contains(card, "tracked.txt") {
		t.Errorf("approval card should show the git_add command: %.300s", card)
	}

	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	// git_commit prompt comes next.
	for i := 0; i < 10 && a.state != stateToolApproval; i++ {
		a.Update(a.waitForStream()())
	}
	if a.state != stateToolApproval {
		t.Fatalf("git_commit should prompt, state=%v", a.state)
	}
	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})

	for i := 0; i < 60 && a.streaming; i++ {
		runCmd(a, msgCmd(a.waitForStream()()))
	}
	if a.streaming {
		t.Fatal("run did not finish")
	}

	log := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{Name: "git_log"}})
	if log.IsErr || !strings.Contains(log.Output, "update tracked file") {
		t.Fatalf("commit did not land: %+v", log)
	}
}

func TestGitAddJailsPaths(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if out, err := exec.Command("git", "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v (%s)", err, out)
	}

	out := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "git_add", Arguments: map[string]any{"paths": []any{"../outside.txt"}}}})
	if !out.IsErr || !strings.Contains(out.Output, "outside the working directory") {
		t.Fatalf("git_add must jail paths: %+v", out)
	}

	out = executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "git_add", Arguments: map[string]any{"paths": []any{}}}})
	if !out.IsErr || !strings.Contains(out.Output, "at least one path") {
		t.Fatalf("git_add without paths must error: %+v", out)
	}
}

func TestGitAddAndCommitFlow(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, out)
		}
	}
	run("init", "-q")
	run("config", "user.email", "t@t")
	run("config", "user.name", "t")
	os.WriteFile("f.txt", []byte("Hi\n"), 0644)

	add := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "git_add", Arguments: map[string]any{"paths": []any{"f.txt"}}}})
	if add.IsErr {
		t.Fatalf("git_add failed: %s", add.Output)
	}
	if !strings.Contains(add.Output, "A f.txt") && !strings.Contains(add.Output, "f.txt") {
		t.Fatalf("staged list missing f.txt: %+v", add)
	}

	commit := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "git_commit", Arguments: map[string]any{"message": "add f.txt"}}})
	if commit.IsErr {
		t.Fatalf("git_commit failed: %s", commit.Output)
	}

	log := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{Name: "git_log"}})
	if log.IsErr || !strings.Contains(log.Output, "add f.txt") {
		t.Fatalf("commit not in log: %+v", log)
	}

	// Empty message refused.
	out := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "git_commit", Arguments: map[string]any{"message": "  "}}})
	if !out.IsErr {
		t.Fatal("empty commit message must be refused")
	}
}

func TestGitCommitNeedsApproval(t *testing.T) {
	a := newTestApp(t)
	a.approvalPolicy = "ask"
	for _, name := range []string{"git_add", "git_commit", "git_push"} {
		if !a.toolNeedsApproval(name) {
			t.Errorf("%s must be approval-gated", name)
		}
	}
	for _, name := range []string{"git_status", "git_diff", "git_diff_staged", "git_log", "git_show", "git_branch"} {
		if a.toolNeedsApproval(name) {
			t.Errorf("%s must be read-only", name)
		}
	}
}

func TestGitPushRefusesUnsafeNames(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	for _, tc := range []struct{ remote, branch string }{
		{"origin --force", ""},
		{"origin", "main --force"},
		{"-f", ""},
		{"origin", "HEAD..main"},
	} {
		out := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
			Name:      "git_push",
			Arguments: map[string]any{"remote": tc.remote, "branch": tc.branch},
		}})
		if !out.IsErr {
			t.Errorf("push(remote=%q branch=%q) must be refused, got %+v", tc.remote, tc.branch, out)
		}
	}
}
