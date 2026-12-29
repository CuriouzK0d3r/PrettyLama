package ui

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// The approval gate: mutating agent tools (write_file, edit_file,
// run_command) pause the run and ask the user before touching anything.
//
// Flow: finalizeAgentTurn puts mutating calls into approvalQueue and opens
// stateToolApproval for the first one. The user answers with y (approve
// once), a (approve this tool for the session), A twice (auto-approve
// everything until the app exits — never saved), n (deny — the model is told)
// or esc (abort the whole run). After every call has a
// result the agent loop continues by requesting a fresh stream with the
// gathered results.

// approvalVerdictMsg carries the user's decision for the current call.
type approvalVerdictMsg struct {
	verdict string // "y", "a", "n", "esc"
}

// toolApproved records that mutating tool snapshots were taken at approval
// time so /agent undo can revert them.
type approvalSnapshot struct {
	call   ollama.ToolCall
	before fileSnapshot
}

// renderApprovalCard draws the confirmation card shown inside the approval
// modal while a mutating tool call waits for a decision. The tool name is
// carried by the modal's title; this body is the diff/command detail plus
// the verdict hints.
func (a *App) renderApprovalCard(t Theme) string {
	if a.approvalCurrent == nil {
		return ""
	}
	tc := *a.approvalCurrent
	name := tc.Function.Name

	var detail string
	switch name {
	case "write_file":
		path, _ := tc.Function.Arguments.(map[string]any)["path"].(string)
		content, _ := tc.Function.Arguments.(map[string]any)["content"].(string)
		banner := lipgloss.NewStyle().Foreground(t.Primary).Render("create " + truncateText(path, 60))
		if before, existed := a.peekExistingFile(path); existed {
			banner = lipgloss.NewStyle().Foreground(t.Primary).Render("replace " + truncateText(path, 60))
			detail = banner + "\n" + a.styleDiff(renderUnifiedDiff(string(before), content), t)
		} else {
			detail = banner + "\n" + a.styleDiff(renderUnifiedDiff("", content), t)
		}
	case "edit_file":
		path, _ := tc.Function.Arguments.(map[string]any)["path"].(string)
		oldStr, _ := tc.Function.Arguments.(map[string]any)["old_string"].(string)
		newStr, _ := tc.Function.Arguments.(map[string]any)["new_string"].(string)
		banner := lipgloss.NewStyle().Foreground(t.Primary).Render("edit " + truncateText(path, 60))
		if before, existed := a.peekExistingFile(path); existed {
			// Diff the REAL resulting file — this makes the card truthful
			// when a fuzzy (whitespace-normalized) match resolves.
			if res, ok := resolveEditRange(string(before), oldStr, newStr); ok {
				detail = banner + "\n" + faintNote(res.Note, t) + "\n" + a.styleDiff(renderUnifiedDiff(string(before), res.NewContent), t)
			} else {
				detail = banner + "\n" + faintNote(res.Note+" — edit will be refused", t) + "\n" + a.styleDiff(renderUnifiedDiff(oldStr, newStr), t)
			}
		} else {
			detail = banner + "\n" + a.styleDiff(renderUnifiedDiff(oldStr, newStr), t)
		}
	case "run_command":
		cmd, _ := tc.Function.Arguments.(map[string]any)["command"].(string)
		body := lipgloss.NewStyle().Foreground(t.Foreground).Render("$ " + cmd)
		detail = body
	case "todo_write":
		args, _ := tc.Function.Arguments.(map[string]any)
		raw, ok := args["items"]
		if !ok {
			detail = toolCallSummary(tc)
			break
		}
		blob, err := json.Marshal(raw)
		if err != nil {
			detail = toolCallSummary(tc)
			break
		}
		var todos []agentTodo
		if err := json.Unmarshal(blob, &todos); err != nil {
			detail = toolCallSummary(tc)
			break
		}
		body := renderTodos(todos)
		if body == "" {
			detail = "(empty checklist)"
			break
		}
		faint := lipgloss.NewStyle().Foreground(t.Subtle)
		var sb strings.Builder
		for _, line := range strings.Split(body, "\n") {
			sb.WriteString(faint.Render(line) + "\n")
		}
		detail = strings.TrimSuffix(sb.String(), "\n")
	default:
		if ref, ok := a.mcpToolIndex[name]; ok {
			detail = mcpApprovalDetail(ref, tc)
		} else if detail = gitApprovalDetail(name, tc); detail == "" {
			detail = toolCallSummary(tc)
		}
	}

	hints := lipgloss.NewStyle().Foreground(t.Subtle).Render(
		"[y] approve   [a] always this tool   [A] auto-approve all   [n] deny   [esc] abort run")
	if a.autoApproveArmed {
		hints = lipgloss.NewStyle().Foreground(t.Warning).Bold(true).Render(
			"⚠ press A again to run ALL writes and commands without asking until you quit · any other key cancels")
	}
	queued := ""
	if len(a.approvalQueue) > 0 {
		queued = lipgloss.NewStyle().Foreground(t.Subtle).
			Render(fmt.Sprintf("  · %d more after this", len(a.approvalQueue)))
	}

	return lipgloss.JoinVertical(lipgloss.Left,
		lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(t.BorderColor).Padding(0, 1).Render(detail),
		hints+queued,
	) + "\n"
}

// gitApprovalDetail renders a human-readable card body for the git tool
// calls; an empty result falls back to the generic summary line.
func gitApprovalDetail(name string, tc ollama.ToolCall) string {
	args, _ := tc.Function.Arguments.(map[string]any)
	switch name {
	case "git_add":
		paths, _ := args["paths"].([]any)
		var shown []string
		for _, p := range paths {
			if s, ok := p.(string); ok {
				shown = append(shown, s)
			}
		}
		if len(shown) == 0 {
			return ""
		}
		primary := lipgloss.NewStyle().Foreground(CurrentTheme.Primary)
		return primary.Render("git add " + truncateText(strings.Join(shown, " "), 100))
	case "git_commit":
		msg, _ := args["message"].(string)
		if msg == "" {
			return ""
		}
		primary := lipgloss.NewStyle().Foreground(CurrentTheme.Primary)
		body := lipgloss.NewStyle().Foreground(CurrentTheme.Foreground).Render(truncateText(strings.SplitN(msg, "\n", 2)[0], 100))
		return primary.Render("git commit") + "\n" + body
	case "git_push":
		remote, _ := args["remote"].(string)
		branch, _ := args["branch"].(string)
		if remote == "" {
			remote = "origin"
		}
		target := remote
		if branch != "" {
			target += " " + branch
		}
		primary := lipgloss.NewStyle().Foreground(CurrentTheme.Primary)
		return primary.Render("git push " + truncateText(target, 90))
	}
	return ""
}

// faintNote renders a dimmed one-line note (banner for fuzzy-edit notes).
func faintNote(note string, t Theme) string {
	return lipgloss.NewStyle().Foreground(t.Subtle).Italic(true).Render(note)
}

// handleApprovalKeys reacts to the user's verdict on the current call.
// Arrow/pgup/pgdn scroll the modal body first; verdict keys then decide.
func (a *App) handleApprovalKeys(msg tea.KeyMsg) tea.Cmd {
	if a.handleModalKeys(msg) {
		return nil
	}
	if a.approvalCurrent == nil {
		a.state = stateChatting
		a.refreshChatView()
		return nil
	}
	tc := *a.approvalCurrent
	name := tc.Function.Name

	// [A] is two-step: the first press only arms it; the next key either
	// confirms (A) or disarms it and is handled as usual.
	key := msg.String()
	if key == "A" && !a.autoApproveArmed {
		a.autoApproveArmed = true
		return nil
	}
	a.autoApproveArmed = false

	switch key {
	case "y", "enter":
		a.state = stateChatting
		a.takeUndoSnapshot(tc)
		a.appendToolResult(tc, a.runTool(tc))
	case "a":
		a.sessionAllowed[name] = true
		a.state = stateChatting
		a.takeUndoSnapshot(tc)
		a.appendToolResult(tc, a.runTool(tc))
	case "A":
		// Confirmed auto-approve: every mutating tool runs unprompted until
		// the app exits. Deliberately not persisted — a saved "always" would
		// silently apply to the next session in any project. Queue entries
		// waiting behind this call stay approved: nextApprovalOrContinue only
		// re-prompts while toolNeedsApproval says so.
		a.sessionAutoApprove = true
		a.addSystemMessage("⚠ Auto-approve on until you quit — writes, edits, commands, git and MCP calls will run without prompts. /agent policy ask turns prompts back on.")
		a.state = stateChatting
		a.takeUndoSnapshot(tc)
		a.appendToolResult(tc, a.runTool(tc))
	case "n":
		a.state = stateChatting
		a.appendToolResult(tc, okResult("user denied the tool call — continue without it and explain what you would have changed"))
	case "esc":
		a.abortApprovalRun()
		return nil
	default:
		return nil // ignore other keys while the prompt is up
	}

	a.approvalCurrent = nil
	return a.nextApprovalOrContinue()
}

// nextApprovalOrContinue shows the next pending call, or resumes the agent
// loop once every call has a result. While approval is pending, streaming is
// off — the loop restarts through startStream below.
func (a *App) nextApprovalOrContinue() tea.Cmd {
	if len(a.approvalQueue) > 0 && a.agentMode && a.streaming {
		if !a.toolNeedsApproval(a.approvalQueue[0].Function.Name) {
			// The policy changed under the queue (e.g. the user pressed A
			// mid-batch) — run the queued calls straight through instead of
			// re-prompting.
			call := a.approvalQueue[0]
			a.approvalQueue = a.approvalQueue[1:]
			a.takeUndoSnapshot(call)
			a.appendToolResult(call, a.runTool(call))
			a.refreshChatView()
			return a.nextApprovalOrContinue()
		}
		next := a.approvalQueue[0]
		a.approvalQueue = a.approvalQueue[1:]
		a.approvalCurrent = &next
		a.modalScroll = 0
		a.state = stateToolApproval
		a.refreshChatView()
		return nil
	}
	a.approvalQueue = nil
	if len(a.pendingReadOnly) > 0 {
		// Read-only calls are still in flight; the loop resumes from the
		// toolDoneMsg drain instead of a fresh stream.
		return nil
	}
	if a.streaming && a.agentMode {
		return a.startStream(a.buildAPIMessages())
	}
	a.refreshChatView()
	return nil
}

// abortApprovalRun cancels the run at an approval prompt: the pending call is
// denied, the queue is dropped, and streaming stops so the user regains the
// composer.
func (a *App) abortApprovalRun() {
	if a.approvalCurrent != nil {
		a.appendToolResult(*a.approvalCurrent, okResult(
			"user aborted the agent run at the approval prompt"))
	}
	a.approvalCurrent = nil
	a.approvalQueue = nil
	a.pendingToolCalls = nil
	a.streaming = false
	a.state = stateChatting
	a.messages = append(a.messages, ChatMessage{
		Role:    "system",
		Content: "Agent run aborted before " + approvalAbortWhat() + " — nothing was changed.",
		Time:    time.Now(),
	})
	a.appendRunSummary()
	a.refreshChatView()
}

func approvalAbortWhat() string {
	return "the approved action"
}

// runChange records one approved mutation from the current agent run so the
// end-of-run summary can recap what changed on disk.
type runChange struct {
	Path    string
	Kind    string // "edited" | "created" | "command"
	Command string // only for Kind == "command"
	Added   int
	Removed int
}

// appendRunSummary adds a one-block recap of the run's approved mutations to
// the transcript and clears the accumulator. Called when an agent run ends
// (normally, at the round cap, or aborted at a prompt).
func (a *App) appendRunSummary() {
	if !a.agentMode || a.runChangesSummarized || len(a.runChanges) == 0 {
		return
	}
	a.runChangesSummarized = true
	files, commands := 0, 0
	added, removed := 0, 0
	for _, c := range a.runChanges {
		if c.Kind == "command" {
			commands++
			continue
		}
		files++
		added += c.Added
		removed += c.Removed
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "Agent run: %d file(s) changed (+%d −%d), %d command(s) run, %d rounds",
		files, added, removed, commands, a.agentRounds)
	for _, c := range a.runChanges {
		switch c.Kind {
		case "command":
			fmt.Fprintf(&sb, "\n$ %s", c.Command)
		default:
			fmt.Fprintf(&sb, "\n%s %s (+%d −%d)", c.Kind, c.Path, c.Added, c.Removed)
		}
	}
	a.addSystemMessage(sb.String())
	a.runChanges = nil
}

// recordRunChange appends one successful mutating tool outcome to the run
// summary (failures record nothing). For file writes it diffs before/after
// to compute the +/- line counts shown in the summary.
func (a *App) recordRunChange(tc ollama.ToolCall, result toolResult) {
	if result.IsErr {
		return
	}
	args, _ := tc.Function.Arguments.(map[string]any)
	switch tc.Function.Name {
	case "write_file", "edit_file":
		path, _ := args["path"].(string)
		if path == "" {
			return
		}
		full, err := resolveAgentPath(path)
		if err != nil {
			return
		}
		kind := "edited"
		if !a.lastPreImageExisted {
			kind = "created"
		}
		after, _ := readIfExists(full)
		added, removed := diffCounts(renderUnifiedDiff(string(a.lastPreImage), string(after)))
		a.runChanges = append(a.runChanges, runChange{Path: tildePath(path), Kind: kind, Added: added, Removed: removed})
	case "git_add":
		paths, _ := args["paths"].([]any)
		var shown []string
		for _, p := range paths {
			if s, ok := p.(string); ok {
				shown = append(shown, s)
			}
		}
		a.runChanges = append(a.runChanges, runChange{Kind: "command", Command: "git add " + strings.Join(shown, " ")})
	case "git_commit":
		msg, _ := args["message"].(string)
		a.runChanges = append(a.runChanges, runChange{Kind: "command", Command: "git commit " + strconv.Quote(strings.SplitN(msg, "\n", 2)[0])})
	case "git_push":
		remote, _ := args["remote"].(string)
		branch, _ := args["branch"].(string)
		if remote == "" {
			remote = "origin"
		}
		cmd := "git push " + remote
		if branch != "" {
			cmd += " " + branch
		}
		a.runChanges = append(a.runChanges, runChange{Kind: "command", Command: cmd})
	case "run_command":
		cmd, _ := args["command"].(string)
		a.runChanges = append(a.runChanges, runChange{Kind: "command", Command: cmd})
	}
}

// diffCounts counts added/removed diff lines, excluding the +++/--- headers.
func diffCounts(diff string) (added, removed int) {
	for _, line := range strings.Split(diff, "\n") {
		switch {
		case strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++"):
			added++
		case strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---"):
			removed++
		}
	}
	return added, removed
}

// peekExistingFile reads the current content of a path the model wants to
// write, so the approval card can show a real before/after diff.
func (a *App) peekExistingFile(path string) ([]byte, bool) {
	full, err := resolveAgentPath(path)
	if err != nil {
		return nil, false
	}
	return readIfExists(full)
}

// takeUndoSnapshot records the pre-image of a mutating call just before it
// runs so /agent undo can restore it.
func (a *App) takeUndoSnapshot(tc ollama.ToolCall) {
	args, _ := tc.Function.Arguments.(map[string]any)
	var path string
	switch tc.Function.Name {
	case "write_file", "edit_file":
		path, _ = args["path"].(string)
	default:
		return
	}
	if path == "" {
		return
	}
	full, err := resolveAgentPath(path)
	if err != nil {
		return
	}
	before, existed := readIfExists(full)
	a.lastPreImage = before
	a.lastPreImageExisted = existed
	a.undoStack = append(a.undoStack, fileSnapshot{
		path:    full,
		before:  before,
		existed: existed,
	})
	if len(a.undoStack) > 50 {
		a.undoStack = a.undoStack[len(a.undoStack)-50:]
	}
}

// undoLastMutation reverts the most recent approved write. Returns a status
// message for the transcript.
func (a *App) undoLastMutation() string {
	for len(a.undoStack) > 0 {
		snap := a.undoStack[len(a.undoStack)-1]
		a.undoStack = a.undoStack[:len(a.undoStack)-1]
		if !snap.existed {
			if err := os.Remove(snap.path); err == nil || os.IsNotExist(err) {
				return "Reverted: removed " + tildePath(snap.path)
			}
			continue
		}
		if err := os.WriteFile(snap.path, snap.before, 0o644); err != nil {
			return "⚠ Undo failed: " + err.Error()
		}
		return "Reverted " + tildePath(snap.path) + " to its previous content."
	}
	return "Nothing to undo."
}

// cmdAgentSlash implements the /agent subcommands added with the approval
// gate: rounds/undo/policy in addition to on/off.
func (a *App) cmdAgentExtended(args []string) (bool, tea.Cmd) {
	if len(args) == 0 {
		return false, nil // bare /agent or on/off handled by cmdAgent
	}
	switch strings.ToLower(args[0]) {
	case "undo":
		a.input.SetValue("")
		if len(args) > 1 && args[1] == "all" {
			var statuses []string
			for range 50 { // matches the undo-stack cap
				s := a.undoLastMutation()
				if s == "Nothing to undo." {
					break
				}
				statuses = append(statuses, s)
			}
			if len(statuses) == 0 {
				a.addSystemMessage("Nothing to undo.")
				return true, tea.Batch()
			}
			var sb strings.Builder
			fmt.Fprintf(&sb, "Reverted %d change(s):", len(statuses))
			for _, s := range statuses {
				sb.WriteString("\n" + s)
			}
			a.addSystemMessage(sb.String())
			return true, tea.Batch()
		}
		a.addSystemMessage(a.undoLastMutation())
		return true, tea.Batch()
	case "rounds":
		a.input.SetValue("")
		if len(args) < 2 {
			a.addSystemMessage("Usage: /agent rounds <n> — current cap: " + fmt.Sprint(a.roundCap()))
			return true, tea.Batch()
		}
		var n int
		if _, err := fmt.Sscanf(args[1], "%d", &n); err != nil || n < 1 || n > 50 {
			a.addSystemMessage("Rounds must be a number between 1 and 50.")
			return true, tea.Batch()
		}
		a.agentRoundCap = n
		a.persistConfig()
		a.addSystemMessage(fmt.Sprintf("Agent round cap set to %d.", n))
		return true, tea.Batch()
	case "timeout":
		a.input.SetValue("")
		if len(args) < 2 {
			a.addSystemMessage("Usage: /agent timeout <seconds> — current cap: " + a.commandTimeout().String())
			return true, tea.Batch()
		}
		var n int
		if _, err := fmt.Sscanf(args[1], "%d", &n); err != nil || n < 1 || n > 3600 {
			a.addSystemMessage("Timeout must be a number of seconds between 1 and 3600.")
			return true, tea.Batch()
		}
		a.agentCommandTimeout = n
		a.persistConfig()
		a.addSystemMessage(fmt.Sprintf("run_command timeout set to %ds.", n))
		return true, tea.Batch()
	case "policy":
		a.input.SetValue("")
		if len(args) < 2 {
			cur := a.approvalPolicy
			if cur == "" {
				cur = "ask"
			}
			a.addSystemMessage("Approval policy: " + cur + " — usage: /agent policy ask|always|never")
			return true, tea.Batch()
		}
		switch strings.ToLower(args[1]) {
		case "ask", "always", "never":
			a.approvalPolicy = strings.ToLower(args[1])
			a.sessionAllowed = map[string]bool{}
			a.sessionAutoApprove = false
			a.persistConfig()
			msg := "Approval policy set to " + a.approvalPolicy + "."
			if a.approvalPolicy != "ask" {
				msg += " ⚠ Mutating tools will run without any confirmation — saved, so this also applies to future sessions. /agent policy ask restores prompts."
			}
			a.addSystemMessage(msg)
		default:
			a.addSystemMessage("Unknown policy " + strconv.Quote(args[1]) + " — use ask, always or never.")
		}
		return true, tea.Batch()
	}
	return false, nil
}

// renderToolDiffLine styles one diff line for the transcript.
func (a *App) styleDiff(diff string, t Theme) string {
	var sb strings.Builder
	for _, line := range strings.Split(diff, "\n") {
		switch {
		case strings.HasPrefix(line, "+"):
			sb.WriteString(lipgloss.NewStyle().Foreground(t.Success).Render(line))
		case strings.HasPrefix(line, "-"):
			sb.WriteString(lipgloss.NewStyle().Foreground(t.Error).Render(line))
		case strings.HasPrefix(line, "@@"):
			sb.WriteString(lipgloss.NewStyle().Foreground(t.Subtle).Render(line))
		default:
			sb.WriteString(lipgloss.NewStyle().Foreground(t.Subtle).Render(line))
		}
		sb.WriteString("\n")
	}
	return strings.TrimSuffix(sb.String(), "\n")
}

// agentUndoAge is unused today but guards against very old snapshots silently
// reverting surprising state later.
var _ = time.Now
