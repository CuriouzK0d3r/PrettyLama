package ui

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"
)

// The agent's planning scratchpad: todo_write lets the model maintain a
// visible checklist of its plan. Output lines use "[x]"/"[ ]" prefixes so
// elideToolContent keeps them verbatim in API replays (the checklist IS the
// model's memory of the plan) while renderToolResult upgrades them to ☑/☐.

// agentTodoMaxItems bounds a single todo_write call — plans longer than this
// are almost certainly runaway output.
const agentTodoMaxItems = 20

type agentTodo struct {
	Text string
	Done bool
}

// runTool routes one tool call: todo_write updates the scratchpad and other
// tools fall through to executeTool. All mutating calls (and their undo
// snapshots and change tracking) go through here.
func (a *App) runTool(tc ollama.ToolCall) toolResult {
	if ref, ok := a.mcpToolIndex[tc.Function.Name]; ok {
		return a.runMCPTool(ref, tc)
	}
	var result toolResult
	if tc.Function.Name == "todo_write" {
		result = a.applyTodoWrite(tc)
	} else {
		result = executeTool(tc, a.commandTimeout())
	}
	a.recordRunChange(tc, result)
	return result
}

// applyTodoWrite replaces the current plan checklist with the call's items.
func (a *App) applyTodoWrite(tc ollama.ToolCall) toolResult {
	args, _ := tc.Function.Arguments.(map[string]any)
	raw, ok := args["items"]
	if !ok {
		return errResult("error: todo_write requires an 'items' array")
	}
	blob, err := json.Marshal(raw)
	if err != nil {
		return errResult("error: todo_write items are not readable: %s", err)
	}
	var todos []agentTodo
	if err := json.Unmarshal(blob, &todos); err != nil {
		return errResult("error: todo_write items must be objects with a 'text' string (and optional 'done' boolean)")
	}
	for i, todo := range todos {
		if strings.TrimSpace(todo.Text) == "" {
			return errResult("error: todo_write item %d has empty text", i+1)
		}
	}
	if len(todos) > agentTodoMaxItems {
		return errResult("error: todo_write accepts at most %d items (got %d)", agentTodoMaxItems, len(todos))
	}
	for i := range todos {
		todos[i].Text = strings.TrimSpace(todos[i].Text)
	}
	a.agentTodos = todos
	if a.planMode {
		a.savePlanMarkdown()
	}
	var sb strings.Builder
	for _, todo := range a.agentTodos {
		mark := " "
		if todo.Done {
			mark = "x"
		}
		fmt.Fprintf(&sb, "[%s] %s\n", mark, todo.Text)
	}
	return okResult(sb.String())
}

// renderTodos returns the checklist as display text (☑/☐), or "" when empty.
func renderTodos(todos []agentTodo) string {
	var sb strings.Builder
	for _, todo := range todos {
		mark := "☐ "
		if todo.Done {
			mark = "☑ "
		}
		sb.WriteString(mark + todo.Text + "\n")
	}
	return strings.TrimSuffix(sb.String(), "\n")
}
