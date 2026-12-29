package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"

	"github.com/charmbracelet/lipgloss"
)

// Status, info and mode bars shown around the chat transcript, including
// the context gauge and token statistics.

// renderStatusBar draws the two-line chrome above the transcript:
//
//	line 1 (info): llama brand · model · server · tok/s stats · ctx gauge
//	line 2 (mode): mode chips + live status + transient notices + hints
//
// Two lines mean narrow terminals never truncate the model name or the
// status; the chat view height below recomputes automatically.
func (a *App) renderStatusBar(t Theme) string {
	return lipgloss.JoinVertical(lipgloss.Left,
		a.renderInfoBar(t),
		a.renderModeBar(t),
	)
}

func (a *App) renderInfoBar(t Theme) string {
	brand := lipgloss.NewStyle().Foreground(t.Subtle).Bold(true).Render("🦙 PrettyLama")
	sep := lipgloss.NewStyle().Foreground(t.BorderColor).Render("·")

	modelMax := a.width / 3
	if modelMax < 8 {
		modelMax = 8
	}
	model := lipgloss.NewStyle().Foreground(t.Primary).Bold(true).
		Render(truncateText(a.chatModel, modelMax))

	left := lipgloss.JoinHorizontal(lipgloss.Bottom, brand, " ", sep, " ", model)

	// the active server appears as a small @host chip (only when non-default)
	if host := shortServerHost(); host != "" {
		left = lipgloss.JoinHorizontal(lipgloss.Bottom, left, " ", sep, " ",
			lipgloss.NewStyle().Foreground(t.Subtle).Render(host))
	}

	if seg := a.statsSegment(t); seg != "" {
		left = lipgloss.JoinHorizontal(lipgloss.Bottom, left, " ", sep, " ", seg)
	}

	if g := a.contextGauge(t); g != "" {
		left = lipgloss.JoinHorizontal(lipgloss.Bottom, left, " ", sep, " ", g)
	}

	right := lipgloss.JoinHorizontal(lipgloss.Bottom,
		lipgloss.NewStyle().Foreground(t.Subtle).Render(fmt.Sprintf("%d msgs", len(a.messages))),
		"  ",
		lipgloss.NewStyle().Foreground(t.Subtle).Render(strings.ToLower(t.Name)),
	)

	gap := a.width - lipgloss.Width(left) - lipgloss.Width(right) - 2
	line := left
	if gap >= 1 {
		line = left + strings.Repeat(" ", gap) + right
	}

	return lipgloss.NewStyle().
		Width(a.width).
		// one-sided borders need an explicit border style; BorderBottom(true)
		// alone silently draws nothing because no border style is set
		Border(lipgloss.NormalBorder(), false, false, true, false).
		BorderForeground(t.BorderColor).
		Render(line)
}

// shortServerHost renders the active Ollama server as a compact @host chip
// (empty for the default localhost so the bar stays calm).
func shortServerHost() string {
	u := strings.TrimSpace(ollama.BaseURL)
	if u == "" || u == ollama.ResolveBaseURL("") {
		return ""
	}
	return "@" + truncateText(strings.TrimPrefix(strings.TrimPrefix(u, "http://"), "https://"), 22)
}

// modeChip renders one small mode indicator for the status bar's mode line.
func modeChip(t Theme, label string) string {
	return lipgloss.NewStyle().Foreground(t.Secondary).Render(label)
}

func (a *App) renderModeBar(t Theme) string {
	var chips []string
	if a.voiceMode {
		chips = append(chips, modeChip(t, "voice ✓"))
	}
	if a.systemPrompt != "" {
		chips = append(chips, modeChip(t, "sys ✓"))
	}
	if len(a.activeSkills) > 0 {
		chips = append(chips, modeChip(t, "skills ✓"))
	}
	if a.noThink {
		chips = append(chips, modeChip(t, "nothink ✓"))
	}
	if a.agentMode {
		chips = append(chips, modeChip(t, "agent ✓"))
	} else {
		chips = append(chips, lipgloss.NewStyle().Foreground(t.Subtle).Render("agent ✗"))
	}
	if a.agentMode && a.autoApproving() {
		chips = append(chips, lipgloss.NewStyle().Foreground(t.Warning).Bold(true).Render("⚠ auto-approve"))
	}
	if a.planMode {
		chips = append(chips, modeChip(t, "plan ✓"))
	}

	left := strings.Join(chips, "  ")

	// live status sits right after the chips
	var status string
	switch {
	case a.searching:
		a.spinner.Style = lipgloss.NewStyle().Foreground(t.Accent)
		status = a.spinner.View() + " " + shimmerText(t, "Searching", a.mascotFrame)
	case a.summarizing:
		a.spinner.Style = lipgloss.NewStyle().Foreground(t.Accent)
		status = a.spinner.View() + " " + shimmerText(t, "Summarizing", a.mascotFrame)
	case a.streaming:
		word := "Generating"
		if a.streamingRaw.Len() == 0 {
			word = "Thinking"
		}
		a.spinner.Style = lipgloss.NewStyle().Foreground(t.Accent)
		status = a.spinner.View() + " " + shimmerText(t, word, a.mascotFrame)
	case a.state == stateSaving:
		a.spinner.Style = lipgloss.NewStyle().Foreground(t.Success)
		status = a.spinner.View() + lipgloss.NewStyle().Foreground(t.Success).Render(" Saving")
	case a.selectMode:
		status = lipgloss.NewStyle().Foreground(t.Accent).Render("◇ select mode")
	default:
		status = lipgloss.NewStyle().Foreground(t.Subtle).Render("◇ Ready")
	}
	if status != "" && left != "" {
		left += "   " + status
	}

	// queued follow-ups show a persistent counter while they wait for the
	// current reply to finish
	if len(a.queue) > 0 {
		left += "   " + lipgloss.NewStyle().Foreground(t.Secondary).
			Render(fmt.Sprintf("⏳ %d queued", len(a.queue)))
	}

	// transient notices (saved response, errors…) and contextual hints
	right := ""
	if a.notice != "" {
		if time.Now().After(a.noticeExpiry) {
			a.notice = ""
		} else {
			color := t.Success
			if a.noticeIsErr {
				color = t.Error
			}
			right = lipgloss.NewStyle().Foreground(color).
				Render(truncateText(a.notice, maxNoticeWidth))
		}
	}
	if right == "" {
		hintText := "enter send · shift+enter newline · / commands · ctrl+r retry · ctrl+y copy · esc stop · ctrl+h help · ctrl+g select"
		if a.selectMode {
			hintText = "select: drag with mouse · copy with your terminal's shortcut · ctrl+g resume"
		} else if a.mentionActive() {
			hintText = "@ attach: ↑↓ select · enter/tab attach · esc dismiss"
		} else if a.streaming {
			hintText = "enter queues a follow-up · esc stop"
		}
		hintCap := a.width / 2
		if hintCap < 46 {
			hintCap = 46
		}
		right = lipgloss.NewStyle().Foreground(t.Subtle).Render(truncateText(hintText, hintCap))
	}

	gap := a.width - lipgloss.Width(left) - lipgloss.Width(right) - 2
	line := left
	if gap < 1 {
		line = truncateText(left, a.width-2)
	} else {
		line = left + strings.Repeat(" ", gap) + right
	}

	return lipgloss.NewStyle().
		Width(a.width).
		Border(lipgloss.NormalBorder(), false, false, true, false).
		BorderForeground(t.BorderColor).
		Render(line)
}

// contextGauge renders a 5-cell estimate meter for the live status bar:
// filled cells follow the char/4 estimate vs. the auto-compact threshold.
// Empty when there is nothing to measure yet.
func (a *App) contextGauge(t Theme) string {
	if len(a.messages) == 0 {
		return ""
	}
	est := a.estimateTokens()
	barW := 5
	filled := barW * est / autoCompactTokenThreshold
	if filled > barW {
		filled = barW
	}
	color := t.Subtle
	switch {
	case est >= autoCompactTokenThreshold:
		color = t.Error
	case filled >= 3:
		color = t.Accent
	}
	on := lipgloss.NewStyle().Foreground(color).Render("▰")
	off := lipgloss.NewStyle().Foreground(t.BorderColor).Render("▱")
	bar := ""
	for i := 0; i < barW; i++ {
		if i < filled {
			bar += on
		} else {
			bar += off
		}
	}
	return lipgloss.NewStyle().Foreground(t.Subtle).Render("ctx ") + bar
}

// statsSegment renders the tok/s + token count of the last completed reply
// for the status bar's left cluster; empty when no stats have been recorded.
func (a *App) statsSegment(t Theme) string {
	for i := len(a.messages) - 1; i >= 0; i-- {
		if a.messages[i].Role == "assistant" {
			s := a.messages[i].Stats
			if s == nil {
				return ""
			}
			tokPerSec := s.TokPerSec()
			if tokPerSec <= 0 {
				return ""
			}
			style := lipgloss.NewStyle().Foreground(t.Subtle)
			return style.Render(fmt.Sprintf("%.0f tok/s · %s tok", tokPerSec, formatTokCount(s.TokenCount())))
		}
	}
	return ""
}

// formatTokCount humanizes a token count (1420 → "1.4k").
func formatTokCount(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}
