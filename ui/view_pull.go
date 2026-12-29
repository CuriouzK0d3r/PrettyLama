package ui

import (
	"fmt"
	"strings"

	"github.com/CuriouzK0d3r/PrettyLama/mascot"

	"github.com/charmbracelet/lipgloss"
)

// renderPull draws the model-download screen: a bouncing mascot, the model
// name, the current status line, and a determinate progress bar (an
// indeterminate shimmer until layer sizes arrive).
func (a *App) renderPull(t Theme) string {
	pose := mascot.DancingPose(a.mascotFrame / 3)
	mascotRender := renderMascotInline(pose, t)

	title := lipgloss.NewStyle().Foreground(t.Primary).Bold(true).
		Render("Pulling " + a.pullName + "…")
	status := lipgloss.NewStyle().Foreground(t.Subtle).
		Render(truncateText(a.pullStatus, 60))

	barW := 28
	var bar string
	label := ""
	if a.pullPercent < 0 {
		// indeterminate: shimmer until the first progress event
		pos := (a.mascotFrame / 2) % (barW - 1)
		var sb strings.Builder
		for i := 0; i < barW; i++ {
			if i == pos {
				sb.WriteString(lipgloss.NewStyle().Foreground(t.Accent).Render("━"))
			} else {
				sb.WriteString(lipgloss.NewStyle().Foreground(t.BorderColor).Render("─"))
			}
		}
		bar = sb.String()
		label = "…"
	} else {
		filled := barW * a.pullPercent / 100
		var sb strings.Builder
		for i := 0; i < barW; i++ {
			if i < filled {
				sb.WriteString(lipgloss.NewStyle().Foreground(t.Primary).Render("━"))
			} else {
				sb.WriteString(lipgloss.NewStyle().Foreground(t.BorderColor).Render("─"))
			}
		}
		bar = sb.String()
		label = fmt.Sprintf("%d%%", a.pullPercent)
	}

	hint := lipgloss.NewStyle().Foreground(t.Subtle).Render("esc cancels")

	box := lipgloss.JoinVertical(lipgloss.Center,
		title,
		"",
		status,
		"",
		lipgloss.JoinHorizontal(lipgloss.Center, bar, " ", label),
		"",
		hint,
	)

	return lipgloss.Place(a.width, a.height, lipgloss.Center, lipgloss.Center,
		lipgloss.JoinVertical(lipgloss.Center,
			mascotRender,
			"",
			box,
		))
}
