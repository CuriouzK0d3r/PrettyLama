package ui

import (
	"strconv"
	"strings"
	"time"

	"github.com/CuriouzK0d3r/PrettyLama/storage"
)

// Plan mode: while on, the agent is told to lay out its work with todo_write
// before mutating anything, and every plan update is written to a Markdown
// file so the user keeps an inspectable checklist of the run.

// planSavedPath returns the transcript-visible display form of the plan file.
func planSavedPath(full string) string {
	return tildePath(full)
}

// planMarkdown renders the current checklist as a standalone Markdown
// document with front matter and a GitHub-style task list.
func (a *App) planMarkdown() string {
	var sb strings.Builder
	sb.WriteString("---\n")
	sb.WriteString("type: plan\n")
	sb.WriteString("model: " + a.chatModel + "\n")
	sb.WriteString("saved: " + time.Now().Format("2006-01-02 15:04") + "\n")
	done := 0
	for _, todo := range a.agentTodos {
		if todo.Done {
			done++
		}
	}
	sb.WriteString("progress: " + strconv.Itoa(done) + "/" + strconv.Itoa(len(a.agentTodos)) + "\n")
	sb.WriteString("---\n\n")
	sb.WriteString("# Plan\n\n")
	for _, todo := range a.agentTodos {
		mark := " "
		if todo.Done {
			mark = "x"
		}
		sb.WriteString("- [" + mark + "] " + todo.Text + "\n")
	}
	return sb.String()
}

// savePlanMarkdown writes or rewrites this run's plan file. The first save
// allocates ~/.prettylama/saves/plan-<timestamp>.md; later updates for the
// same plan rewrite the same file so the checklist history stays one file
// per run. Returns the path written.
func (a *App) savePlanMarkdown() (string, error) {
	if len(a.agentTodos) == 0 {
		return "", nil
	}
	full, err := storage.SavePlanMarkdown(a.planFile, a.planMarkdown())
	if err != nil {
		if a.planFile != "" {
			a.addSystemMessage("⚠ Could not save plan: " + err.Error())
		}
		return "", err
	}
	if a.planFile == "" {
		a.planFile = full
		a.addSystemMessage("📝 Plan mode: checklist saved to " + planSavedPath(full))
		a.refreshChatView()
	}
	return full, nil
}

// togglePlanMode flips plan mode for the ctrl+l shortcut, reusing /plan's
// on/off paths so the transcript notices and config persistence match.
func (a *App) togglePlanMode() {
	if a.planMode {
		a.cmdPlan([]string{"off"})
		return
	}
	a.cmdPlan(nil)
}

// cmdPlan implements /plan [on|off|save].
func (a *App) cmdPlan(args []string) {
	a.input.SetValue("")
	switch strings.ToLower(strings.Join(args, " ")) {
	case "off", "0", "false":
		a.planMode = false
		a.planFile = ""
		a.persistConfig()
		a.addSystemMessage("Plan mode disabled — todo_write updates stay in the transcript only.")
	case "save":
		if len(a.agentTodos) == 0 {
			a.addSystemMessage("No plan to save — the agent hasn't written a todo_write checklist.")
			break
		}
		if a.planFile == "" {
			if path, err := a.savePlanMarkdown(); err != nil || path == "" {
				if err == nil {
					a.addSystemMessage("Nothing to save.")
				}
				break
			}
			break
		}
		a.savePlanMarkdown()
		a.addSystemMessage("📝 Plan updated at " + planSavedPath(a.planFile))
	case "on", "1", "true", "":
		if a.planMode {
			a.addSystemMessage("Plan mode is already on.")
			break
		}
		a.planMode = true
		a.planFile = ""
		a.persistConfig()
		text := "Plan mode enabled — the agent will lay out its steps with todo_write and the checklist is saved to ~/.prettylama/saves/ as Markdown (updated live as steps complete)."
		if !a.agentMode {
			text += " (Agent mode is off — /agent turns on the toolkit that carries todo_write.)"
		}
		a.addSystemMessage(text)
	default:
		a.addSystemMessage("Usage: /plan [on|off|save] — on: plan with todo_write + Markdown file; off: transcript only; save: rewrite the file now.")
	}
	a.refreshChatView()
}
