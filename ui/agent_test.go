package ui

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"

	tea "github.com/charmbracelet/bubbletea"
)

func TestAgentCommandTogglesMode(t *testing.T) {
	a := newTestApp(t)
	a.state = stateChatting

	a.input.SetValue("/agent")
	a.SlashCommand()
	if !a.agentMode {
		t.Fatal("/agent should enable agent mode")
	}

	a.input.SetValue("/agent off")
	a.SlashCommand()
	if a.agentMode {
		t.Fatal("/agent off should disable agent mode")
	}

	a.input.SetValue("/agent on")
	a.SlashCommand()
	if !a.agentMode {
		t.Fatal("/agent on should enable agent mode")
	}
}

func TestExecuteToolReadsFile(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile("main.go", []byte("package main\n\nfunc main() {}\n"), 0644); err != nil {
		t.Fatal(err)
	}

	out := executeTool(ollama.ToolCall{
		Function: ollama.ToolCallFunction{
			Name:      "read_file",
			Arguments: map[string]any{"path": "main.go"},
		},
	})
	if strings.Contains(out.Output, "error") {
		t.Fatalf("read_file failed: %s", out.Output)
	}
	if !strings.Contains(out.Output, "package main") {
		t.Fatalf("read_file returned wrong content: %q", out.Output)
	}
}

func TestExecuteToolListsFiles(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	os.WriteFile("a.go", []byte("a"), 0644)
	os.Mkdir("sub", 0755)

	out := executeTool(ollama.ToolCall{
		Function: ollama.ToolCallFunction{
			Name:      "list_files",
			Arguments: map[string]any{},
		},
	})
	if strings.Contains(out.Output, "error") {
		t.Fatalf("list_files failed: %s", out.Output)
	}
	if !strings.Contains(out.Output, "a.go") || !strings.Contains(out.Output, "sub/") {
		t.Fatalf("list_files missing entries: %q", out.Output)
	}
}

func TestExecuteToolRejectsPathEscape(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	out := executeTool(ollama.ToolCall{
		Function: ollama.ToolCallFunction{
			Name:      "read_file",
			Arguments: map[string]any{"path": "../secrets"},
		},
	})
	if !strings.Contains(out.Output, "outside the working directory") {
		t.Fatalf("expected escape rejection, got: %q", out.Output)
	}
}

// runCmd exercises a command the way the bubbletea runtime would: run it to
// a message, feed it back into Update, and repeat with whatever comes out
// (including tea.Batch members) until the chain ends.
// msgCmd turns one message into a command so runCmd can drive it.
func msgCmd(msg tea.Msg) tea.Cmd {
	return func() tea.Msg { return msg }
}

// runCmd exercises a command the way the bubbletea runtime would: run it to
// a message, feed it back into Update, and repeat with whatever comes out
// (including tea.Batch members) until the chain ends.
func runCmd(a *App, cmd tea.Cmd) {
	var batch []tea.Cmd
	if cmd != nil {
		batch = append(batch, cmd)
	}
	for len(batch) > 0 {
		c := batch[0]
		batch = batch[1:]
		msg := c()
		if msg == nil {
			continue
		}
		if b, ok := msg.(tea.BatchMsg); ok {
			batch = append(batch, b...)
			continue
		}
		if _, next := a.Update(msg); next != nil {
			batch = append(batch, next)
		}
	}
}

// TestAgentLoopCallsToolThenAnswers drives the full agent loop with a fake
// streamer: the first turn requests read_file, the model is fed the result,
// and the second turn answers without further tool calls.
func TestAgentLoopCallsToolThenAnswers(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile("main.go", []byte("package main\n\nfunc main() {}\n"), 0644); err != nil {
		t.Fatal(err)
	}

	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.agentMode = true

	var calls int
	var toolsPassed bool
	a.streamer = func(ctx context.Context, model string, messages []ollama.Message, noThink bool, tools []ollama.Tool, ch chan<- ollama.StreamEvent, opts ...ollama.Option) {
		defer close(ch)
		calls++
		if calls == 1 {
			if len(tools) > 0 {
				toolsPassed = true
			}
			ch <- ollama.StreamEvent{Content: "Let me look."}
			ch <- ollama.StreamEvent{ToolCalls: []ollama.ToolCall{{
				Function: ollama.ToolCallFunction{
					Name:      "read_file",
					Arguments: map[string]any{"path": "main.go"},
				},
			}}}
			return
		}
		ch <- ollama.StreamEvent{Content: "main.go defines main."}
	}

	a.input.SetValue("explain main.go")
	if cmd := a.sendMessage(); cmd == nil {
		t.Fatal("sendMessage returned nil cmd")
	}
	for i := 0; i < 40 && a.streaming; i++ {
		runCmd(a, msgCmd(a.waitForStream()()))
	}

	if a.streaming {
		t.Fatal("agent loop did not finish")
	}
	if calls != 2 {
		t.Fatalf("expected 2 streamer calls (tool turn + answer turn), got %d", calls)
	}
	if !toolsPassed {
		t.Error("tools should be passed to the model while agent mode is on")
	}

	// user, assistant(toolcall), tool(result), assistant(answer)
	if len(a.messages) != 4 {
		t.Fatalf("expected 4 messages, got %d: %+v", len(a.messages), a.messages)
	}
	if a.messages[1].Role != "assistant" || len(a.messages[1].ToolCalls) != 1 {
		t.Fatalf("expected assistant tool-call message, got %+v", a.messages[1])
	}
	if a.messages[2].Role != "tool" || a.messages[2].Name != "read_file" {
		t.Fatalf("expected read_file tool result, got %+v", a.messages[2])
	}
	if !strings.Contains(a.messages[3].Content, "main.go defines main.") {
		t.Fatalf("expected final answer, got %+v", a.messages[3])
	}
}

// TestAgentModeOffSendsNoTools verifies the model is not handed tools when
// agent mode is disabled.
func TestAgentModeOffSendsNoTools(t *testing.T) {
	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.agentMode = false

	var toolsPassed bool
	a.streamer = func(ctx context.Context, model string, messages []ollama.Message, noThink bool, tools []ollama.Tool, ch chan<- ollama.StreamEvent, opts ...ollama.Option) {
		defer close(ch)
		if len(tools) > 0 {
			toolsPassed = true
		}
		ch <- ollama.StreamEvent{Content: "hi there"}
	}

	a.input.SetValue("hello")
	a.sendMessage()
	for i := 0; i < 10 && a.streaming; i++ {
		a.Update(a.waitForStream()())
	}

	if toolsPassed {
		t.Error("tools should not be sent when agent mode is off")
	}
}

// TestAgentLoopCapsRounds ensures a model that only ever asks for tools
// eventually stops instead of looping forever.
func TestAgentLoopCapsRounds(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile("main.go", []byte("package main\n"), 0644); err != nil {
		t.Fatal(err)
	}

	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.agentMode = true

	var calls int
	a.streamer = func(ctx context.Context, model string, messages []ollama.Message, noThink bool, tools []ollama.Tool, ch chan<- ollama.StreamEvent, opts ...ollama.Option) {
		defer close(ch)
		calls++
		ch <- ollama.StreamEvent{ToolCalls: []ollama.ToolCall{{
			Function: ollama.ToolCallFunction{
				Name:      "read_file",
				Arguments: map[string]any{"path": "main.go"},
			},
		}}}
	}

	a.input.SetValue("loop forever")
	a.sendMessage()
	for i := 0; i < 200 && a.streaming; i++ {
		runCmd(a, msgCmd(a.waitForStream()()))
	}

	if a.streaming {
		t.Fatal("agent loop should stop on its own after the round cap")
	}
	if calls != agentMaxRounds+1 {
		t.Fatalf("expected %d streamer calls, got %d", agentMaxRounds+1, calls)
	}
	last := a.messages[len(a.messages)-1]
	if last.Role != "system" || !strings.Contains(last.Content, "Agent stopped after") {
		t.Fatalf("expected stop notice, got %+v", last)
	}
}
