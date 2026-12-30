package ui

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/CuriouzK0d3r/PrettyLama/internal/testhome"
	"github.com/CuriouzK0d3r/PrettyLama/ollama"
	"github.com/CuriouzK0d3r/PrettyLama/storage"

	tea "github.com/charmbracelet/bubbletea"
)

func TestRunSummaryAndUndoAll(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.agentMode = true
	a.approvalPolicy = "never"

	var calls int
	a.streamer = func(ctx context.Context, model string, messages []ollama.Message, noThink bool, tools []ollama.Tool, ch chan<- ollama.StreamEvent, opts ...ollama.Option) {
		defer close(ch)
		calls++
		if calls == 1 {
			ch <- ollama.StreamEvent{ToolCalls: []ollama.ToolCall{
				{Function: ollama.ToolCallFunction{Name: "write_file", Arguments: map[string]any{"path": "a.txt", "content": "one\ntwo\nthree\n"}}},
				{Function: ollama.ToolCallFunction{Name: "write_file", Arguments: map[string]any{"path": "b.txt", "content": "just one\n"}}},
			}}
			return
		}
		ch <- ollama.StreamEvent{Content: "finished"}
	}

	a.input.SetValue("write both")
	a.sendMessage()
	for i := 0; i < 60 && a.streaming; i++ {
		runCmd(a, msgCmd(a.waitForStream()()))
	}
	if a.streaming {
		t.Fatal("run did not finish")
	}

	var summary *ChatMessage
	for i := range a.messages {
		m := &a.messages[i]
		if m.Role == "system" && strings.Contains(m.Content, "Agent run:") {
			summary = &a.messages[i]
		}
	}
	if summary == nil {
		t.Fatalf("missing run summary: %+v", a.messages)
	}
	if !strings.Contains(summary.Content, "2 file(s) changed") || !strings.Contains(summary.Content, "a.txt") || !strings.Contains(summary.Content, "b.txt") {
		t.Errorf("summary must list both files: %q", summary.Content)
	}
	if !strings.Contains(summary.Content, "+4") || !strings.Contains(summary.Content, "−0") {
		t.Errorf("summary line counts wrong: %q", summary.Content)
	}

	// /agent undo all reverts both in one system message.
	a.input.SetValue("/agent undo all")
	a.SlashCommand()
	var undo *ChatMessage
	for i := len(a.messages) - 1; i >= 0; i-- {
		if a.messages[i].Role == "system" && strings.Contains(a.messages[i].Content, "Reverted") {
			undo = &a.messages[i]
			break
		}
	}
	if undo == nil {
		t.Fatal("missing undo-all message")
	}
	if got := strings.Count(undo.Content, "\nReverted"); got != 2 {
		t.Errorf("undo-all should revert both files in one message, reverted %d: %q", got, undo.Content)
	}
	if _, err := os.Stat("a.txt"); !os.IsNotExist(err) {
		t.Error("a.txt should be removed")
	}
	if _, err := os.Stat("b.txt"); !os.IsNotExist(err) {
		t.Error("b.txt should be removed")
	}
}

// ---- A key: confirmed, session-only auto-approve ----------------------------

func TestApprovalAutoApproveKeyNeedsConfirmationAndIsSessionOnly(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.agentMode = true
	a.approvalPolicy = "ask"
	a.sessionAllowed = map[string]bool{}

	promptCount := 0
	var calls int
	a.streamer = func(ctx context.Context, model string, messages []ollama.Message, noThink bool, tools []ollama.Tool, ch chan<- ollama.StreamEvent, opts ...ollama.Option) {
		defer close(ch)
		calls++
		if calls == 1 {
			ch <- ollama.StreamEvent{ToolCalls: []ollama.ToolCall{
				{Function: ollama.ToolCallFunction{Name: "write_file", Arguments: map[string]any{"path": "one.txt", "content": "first"}}},
				{Function: ollama.ToolCallFunction{Name: "write_file", Arguments: map[string]any{"path": "two.txt", "content": "second"}}},
			}}
			return
		}
		ch <- ollama.StreamEvent{Content: "ok"}
	}

	a.input.SetValue("write both")
	a.sendMessage()
	for i := 0; i < 40 && a.state != stateToolApproval && a.streaming; i++ {
		runCmd(a, msgCmd(a.waitForStream()()))
	}
	if a.state != stateToolApproval {
		t.Fatalf("expected approval prompt, state=%v", a.state)
	}
	promptCount++

	// The first A only arms auto-approve: nothing runs yet and the hint
	// line turns into a warning.
	pressA := func() { a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("A")}) }
	pressA()
	if a.sessionAutoApprove || a.state != stateToolApproval {
		t.Fatal("a single A must not auto-approve")
	}
	if card := stripANSI(a.renderApprovalCard(CurrentTheme)); !strings.Contains(card, "press A again") {
		t.Errorf("armed card should warn before confirming:\n%s", card)
	}
	// The second A confirms, for this session only: nothing is saved.
	pressA()
	if !a.sessionAutoApprove {
		t.Fatal("A A must turn on session auto-approve")
	}
	if a.approvalPolicy != "ask" {
		t.Errorf("A must not change the saved policy, got %q", a.approvalPolicy)
	}
	if cfg, _ := storage.LoadConfig(); cfg != nil && cfg.ApprovalPolicy != "" && cfg.ApprovalPolicy != "ask" {
		t.Errorf("A must not persist auto-approve, config has %q", cfg.ApprovalPolicy)
	}
	if bar := stripANSI(a.renderModeBar(CurrentTheme)); !strings.Contains(bar, "auto-approve") {
		t.Errorf("mode bar should warn while auto-approving: %q", bar)
	}

	// The whole run finishes with no further prompts.
	for i := 0; i < 60 && a.streaming; i++ {
		if a.state == stateToolApproval {
			promptCount++
		}
		runCmd(a, msgCmd(a.waitForStream()()))
	}
	if promptCount != 1 {
		t.Fatalf("A must suppress later prompts, saw %d", promptCount)
	}
	if a.streaming {
		t.Fatal("run did not finish")
	}
	for _, f := range []string{"one.txt", "two.txt"} {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Errorf("%s not written: %v", f, err)
		} else if len(data) == 0 {
			t.Errorf("%s is empty", f)
		}
	}

	// A later run has no prompts at all (policy persists in-session).
	calls = 0
	a.input.SetValue("write again")
	a.sendMessage()
	promptCount = 0
	for i := 0; i < 60 && a.streaming; i++ {
		if a.state == stateToolApproval {
			promptCount++
		}
		runCmd(a, msgCmd(a.waitForStream()()))
	}
	if promptCount != 0 {
		t.Fatalf("policy=always must not prompt again, saw %d", promptCount)
	}

	// /agent policy ask restores prompts.
	a.input.SetValue("/agent policy ask")
	a.SlashCommand()
	if !a.toolNeedsApproval("write_file") {
		t.Fatal("policy ask should re-enable prompts")
	}
}

// ---- plan mode ---------------------------------------------------------------

func TestPlanModeToggleAndTranscript(t *testing.T) {
	a := newTestApp(t)
	a.state = stateChatting

	a.input.SetValue("/plan")
	a.SlashCommand()
	if !a.planMode {
		t.Fatal("/plan should enable plan mode")
	}
	found := false
	for _, m := range a.messages {
		if m.Role == "system" && strings.Contains(m.Content, "Plan mode enabled") {
			found = true
		}
	}
	if !found {
		t.Error("missing plan-mode notice")
	}

	a.input.SetValue("/plan off")
	a.SlashCommand()
	if a.planMode {
		t.Fatal("/plan off should disable plan mode")
	}

	// Unknown subcommand is rejected without flipping.
	a.input.SetValue("/plan bogus")
	a.SlashCommand()
	if a.planMode {
		t.Fatal("bogus /plan subcommand must not enable plan mode")
	}
}

func TestPlanModeSavesMarkdownOnTodoWrite(t *testing.T) {
	t.Chdir(t.TempDir())
	testhome.Set(t, t.TempDir()) // isolate ~/.prettylama/saves

	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.agentMode = true
	a.approvalPolicy = "never"
	a.planMode = true

	var calls int
	a.streamer = func(ctx context.Context, model string, messages []ollama.Message, noThink bool, tools []ollama.Tool, ch chan<- ollama.StreamEvent, opts ...ollama.Option) {
		defer close(ch)
		calls++
		if calls == 1 {
			ch <- ollama.StreamEvent{ToolCalls: []ollama.ToolCall{{
				Function: ollama.ToolCallFunction{Name: "todo_write", Arguments: map[string]any{
					"items": []any{
						map[string]any{"text": "read main.go", "done": true},
						map[string]any{"text": "edit function"},
						map[string]any{"text": "run tests"},
					},
				}},
			}}}
			return
		}
		if calls == 2 {
			ch <- ollama.StreamEvent{ToolCalls: []ollama.ToolCall{{
				Function: ollama.ToolCallFunction{Name: "todo_write", Arguments: map[string]any{
					"items": []any{
						map[string]any{"text": "read main.go", "done": true},
						map[string]any{"text": "edit function", "done": true},
						map[string]any{"text": "run tests"},
					},
				}},
			}}}
			return
		}
		ch <- ollama.StreamEvent{Content: "done"}
	}

	a.input.SetValue("make a plan")
	a.sendMessage()
	for i := 0; i < 60 && a.streaming; i++ {
		runCmd(a, msgCmd(a.waitForStream()()))
	}
	if a.streaming {
		t.Fatal("run did not finish")
	}
	if a.planFile == "" {
		t.Fatal("plan file path not recorded")
	}

	data, err := os.ReadFile(a.planFile)
	if err != nil {
		t.Fatalf("plan file missing: %v", err)
	}
	doc := string(data)
	if !strings.Contains(doc, "type: plan") || !strings.Contains(doc, "model: llama3.2") {
		t.Errorf("front matter missing: %q", doc)
	}
	if !strings.Contains(doc, "- [x] read main.go") || !strings.Contains(doc, "- [ ] run tests") {
		t.Errorf("task list format wrong: %q", doc)
	}
	// The run is over here, so the file reflects the LAST todo_write
	// (2/3 done). The rewrite-in-place contract means one file per run,
	// always mirroring the live checklist.
	if !strings.Contains(doc, "progress: 2/3") {
		t.Errorf("final save should reflect 2/3: %q", doc)
	}

	// The transcript was told where the plan lives.
	notified := false
	for _, m := range a.messages {
		if m.Role == "system" && strings.Contains(m.Content, "checklist saved to") {
			notified = true
		}
	}
	if !notified {
		t.Error("missing save-location notice")
	}

	// /plan save rewrites the same file with the current checklist state.
	a.input.SetValue("/plan save")
	a.SlashCommand()
	data2, err := os.ReadFile(a.planFile)
	if err != nil {
		t.Fatalf("plan file vanished: %v", err)
	}
	doc2 := string(data2)
	if !strings.Contains(doc2, "progress: 2/3") {
		t.Errorf("second save should reflect 2/3: %q", doc2)
	}
	if !strings.Contains(doc2, "- [x] edit function") {
		t.Errorf("second save should mark step 2 done: %q", doc2)
	}
}

func TestPlanModeOffSkipsFile(t *testing.T) {
	testhome.Set(t, t.TempDir())

	a := newTestApp(t)
	a.agentMode = true
	a.planMode = false

	res := a.runTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "todo_write", Arguments: map[string]any{
			"items": []any{map[string]any{"text": "step"}},
		},
	}})
	if res.IsErr {
		t.Fatalf("todo_write failed: %s", res.Output)
	}
	if a.planFile != "" {
		t.Error("plan mode off must not create a plan file")
	}
}

func TestPlanModePersistsInConfig(t *testing.T) {
	testhome.Set(t, t.TempDir())

	a := newTestApp(t)
	a.state = stateChatting
	a.input.SetValue("/plan")
	a.SlashCommand()

	cfg, err := storage.LoadConfig()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if !cfg.PlanMode {
		t.Fatal("plan mode should be persisted to config.json")
	}
}

func TestApprovalAutoApproveDisarmsOnOtherKey(t *testing.T) {
	t.Chdir(t.TempDir())
	a := newTestApp(t)
	a.agentMode = true
	tc := ollama.ToolCall{Function: ollama.ToolCallFunction{Name: "write_file", Arguments: map[string]any{"path": "x.txt", "content": "x"}}}
	a.approvalCurrent = &tc
	a.state = stateToolApproval

	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("A")})
	if !a.autoApproveArmed {
		t.Fatal("first A should arm auto-approve")
	}
	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	if a.autoApproveArmed || a.sessionAutoApprove {
		t.Fatal("another key must disarm without enabling auto-approve")
	}
	if a.state != stateToolApproval || a.approvalCurrent == nil {
		t.Fatal("the pending call must still be waiting for a decision")
	}
	if _, err := os.Stat("x.txt"); err == nil {
		t.Fatal("nothing may run while disarming")
	}
	// A fresh A starts over at the arming step.
	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("A")})
	if a.sessionAutoApprove {
		t.Fatal("A after a disarm must arm again, not confirm")
	}
}

func TestPolicyAskClearsSessionAutoApprove(t *testing.T) {
	a := newTestApp(t)
	a.sessionAutoApprove = true
	a.cmdAgentExtended([]string{"policy", "ask"})
	if a.sessionAutoApprove || a.autoApproving() {
		t.Fatal("/agent policy ask must turn prompts back on")
	}
}
