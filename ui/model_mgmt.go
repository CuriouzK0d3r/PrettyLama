package ui

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"

	tea "github.com/charmbracelet/bubbletea"
)

const pullUsage = "Usage: /pull <model> — e.g. /pull llama3.2:3b or /pull qwen2.5:7b (esc cancels)."

const deleteUsage = "Usage: /delete <model> — removes a locally pulled model (y confirms, n or esc cancels)."

const showUsage = "Usage: /show [model] — shows details for the given model, or the current one."

const psUsage = "Usage: /ps — lists the models loaded in the server's memory (RAM/VRAM use and keep-alive expiry)."

// pullNameRe whitelists model identifiers for /pull and /delete so no
// whitespace, quotes or control characters reach the server URL/body.
var pullNameRe = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._:/-]*$`)

// cmdPull starts a model download. Bare /pull prints usage; a pull while
// streaming or already pulling is refused.
func (a *App) cmdPull(args []string) tea.Cmd {
	a.input.SetValue("")
	if len(args) == 0 {
		a.addSystemMessage(pullUsage)
		return tea.Batch()
	}
	name := strings.TrimSpace(args[0])
	if !pullNameRe.MatchString(name) {
		a.addSystemMessage("⚠ invalid model name — " + pullUsage)
		return tea.Batch()
	}
	if a.streaming || a.searching || a.state == statePulling {
		a.addSystemMessage("⚠ Wait for the current reply (or pull) to finish first.")
		return tea.Batch()
	}
	return a.beginPull(name)
}

// beginPull switches to the pulling screen and starts the download stream.
func (a *App) beginPull(name string) tea.Cmd {
	a.pullName = name
	a.pullStatus = "starting…"
	a.pullPercent = -1
	a.pullLayers = map[string]pullLayer{}
	a.state = statePulling
	a.input.SetValue("")

	ctx, cancel := context.WithCancel(context.Background())
	a.pullCancel = cancel
	a.pullChan = make(chan ollama.PullEvent, 16)
	go ollama.PullModel(ctx, name, a.pullChan)
	return a.waitForPull()
}

// waitForPull hands one pull event per tick into the Update loop.
func (a *App) waitForPull() tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-a.pullChan
		if !ok {
			return pullEventMsg{done: true}
		}
		return pullEventMsg{ev: ev}
	}
}

// updatePull folds one stream line into the pull screen state. Status-only
// lines replace the caption; progress lines update their layer so the
// overall bar reflects every downloading layer at once.
func (a *App) updatePull(ev ollama.PullEvent) {
	if ev.Status != "" {
		a.pullStatus = ev.Status
	}
	if ev.Total > 0 {
		l := a.pullLayers[ev.Digest]
		l.total = ev.Total
		l.completed = ev.Completed
		a.pullLayers[ev.Digest] = l
	}
	a.pullPercent = a.pullOverall()
}

func (a *App) pullOverall() int {
	var total, done int64
	for _, l := range a.pullLayers {
		total += l.total
		done += l.completed
	}
	if total <= 0 {
		return -1
	}
	p := int(float64(done) / float64(total) * 100)
	if p > 100 {
		p = 100
	}
	return p
}

// handlePullKeys owns the pulling screen: esc aborts the download and
// returns to the chat.
func (a *App) handlePullKeys(msg tea.KeyMsg) tea.Cmd {
	if msg.String() != "esc" {
		return nil
	}
	if a.pullCancel != nil {
		a.pullCancel()
		a.pullCancel = nil
	}
	a.state = stateChatting
	a.addSystemMessage("Pull canceled — " + a.pullName + " was not fully downloaded.")
	a.pullName = ""
	return nil
}

// cmdDelete queues a model for deletion and asks for confirmation; the
// actual call runs from handleChatKeys on y (see runDeleteModel).
func (a *App) cmdDelete(args []string) tea.Cmd {
	a.input.SetValue("")
	if len(args) == 0 {
		a.addSystemMessage(deleteUsage)
		return tea.Batch()
	}
	name := strings.TrimSpace(args[0])
	if !pullNameRe.MatchString(name) {
		a.addSystemMessage("⚠ invalid model name — " + deleteUsage)
		return tea.Batch()
	}
	found, cloud := false, false
	for _, m := range a.models {
		if ollama.FormatModelName(m.Name) == name || m.Name == name {
			found = true
			if ollama.FormatSize(m.Size) == "cloud" {
				cloud = true
			}
			break
		}
	}
	if !found {
		a.addSystemMessage(name + " is not in the model list — nothing to delete.")
		return tea.Batch()
	}
	if cloud {
		a.addSystemMessage(name + " is a cloud model — only locally pulled models can be deleted.")
		return tea.Batch()
	}
	if a.deleteConfirm != "" {
		a.addSystemMessage("Already waiting for a delete confirmation — press y or n first.")
		return tea.Batch()
	}
	a.deleteConfirm = name
	a.addSystemMessage("Delete " + name + "? Type y to confirm, n or esc to cancel.")
	return tea.Batch()
}

// runDeleteModel performs a confirmed deletion and refreshes the model list
// in the background (the chat is not interrupted).
func (a *App) runDeleteModel(name string) tea.Cmd {
	a.deleteConfirm = ""
	return func() tea.Msg {
		return deleteDoneMsg{name: name, err: ollama.DeleteModel(name)}
	}
}

// cmdShow prints a model's details as a system card.
func (a *App) cmdShow(args []string) tea.Cmd {
	a.input.SetValue("")
	name := a.chatModel
	if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
		name = strings.TrimSpace(args[0])
	}
	if name == "" {
		a.addSystemMessage(showUsage)
		return tea.Batch()
	}
	return func() tea.Msg {
		details, err := ollama.ShowModel(name)
		return showModelMsg{name: name, details: details, err: err}
	}
}

// cmdPs fetches the loaded-model list in the background; the result lands
// as a system card via psMsg.
func (a *App) cmdPs(args []string) tea.Cmd {
	a.input.SetValue("")
	if len(args) > 0 {
		a.addSystemMessage(psUsage)
		return tea.Batch()
	}
	return func() tea.Msg {
		models, err := ollama.ListRunning()
		return psMsg{models: models, err: err}
	}
}

// cmdVersion reports the PrettyLama build and the connected Ollama server's
// version; the server half arrives via serverVersionMsg.
func (a *App) cmdVersion(args []string) tea.Cmd {
	a.input.SetValue("")
	return func() tea.Msg {
		v, err := ollama.ServerVersion()
		return serverVersionMsg{version: v, err: err}
	}
}

// formatRunningModels renders the /api/ps list as a transcript card: model,
// resident size, VRAM share and keep-alive expiry per loaded model.
func formatRunningModels(models []ollama.RunningModel) string {
	if len(models) == 0 {
		return "No models are loaded in memory right now — the next request will load one. /ctx keep controls how long it stays."
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s loaded in memory:", plural(len(models), "model"))
	for _, m := range models {
		line := "• " + ollama.FormatModelName(m.Name) + " · " + ollama.FormatSize(m.Size)
		if m.SizeVRAM > 0 && m.SizeVRAM < m.Size {
			line += fmt.Sprintf(" (%s on GPU)", ollama.FormatSize(m.SizeVRAM))
		}
		if !m.ExpiresAt.IsZero() {
			if d := time.Until(m.ExpiresAt); d > 0 {
				line += " · unloads in " + formatShortDuration(d)
			} else {
				line += " · unloading"
			}
		}
		sb.WriteString("\n" + line)
	}
	sb.WriteString("\n/ctx keep 0 unloads after the next request · /ctx keep -1 keeps models forever")
	return sb.String()
}

// formatShortDuration renders a keep-alive countdown compactly (45s, 12m, 3h05m).
func formatShortDuration(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	default:
		return fmt.Sprintf("%dh%dm", int(d.Hours()), int(d.Minutes())%60)
	}
}

// refreshModelsCmd re-fetches the model list without leaving the current
// screen, so picker data stays current after pulls and deletions.
func (a *App) refreshModelsCmd() tea.Cmd {
	return func() tea.Msg {
		models, err := ollama.ListModels()
		return modelsRefreshMsg{models: models, err: err}
	}
}

// formatModelDetails renders /api/show output into a compact information
// card for the transcript.
func formatModelDetails(name string, d ollama.ModelDetails) string {
	parts := []string{"📦 " + name}
	if d.Family != "" {
		parts = append(parts, d.Family)
	}
	if d.ParameterSize != "" {
		parts = append(parts, d.ParameterSize)
	}
	if d.Quantization != "" {
		parts = append(parts, d.Quantization)
	}
	if d.Size > 0 {
		parts = append(parts, ollama.FormatSize(d.Size))
	}
	if n, ok := d.ModelParams["general.parameter_count"]; ok {
		if f, ok2 := n.(float64); ok2 && f > 0 {
			parts = append(parts, humanCount(f)+" params")
		}
	}
	if !d.ModifiedAt.IsZero() {
		parts = append(parts, "updated "+ollama.FormatTimeAgo(d.ModifiedAt))
	}
	line := strings.Join(parts, " · ")
	if len(d.Capabilities) > 0 {
		line += "\ncapabilities: " + strings.Join(d.Capabilities, ", ")
	}
	return line
}

// humanCount renders a parameter count (3_200_000_000 → "3.2B").
func humanCount(n float64) string {
	switch {
	case n >= 1_000_000_000:
		return fmt.Sprintf("%.1fB", n/1_000_000_000)
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", n/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fK", n/1_000)
	default:
		return fmt.Sprintf("%.0f", n)
	}
}
