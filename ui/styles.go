package ui

import (
	"strings"

	"github.com/CuriouzK0d3r/PrettyLama/mascot"

	"github.com/charmbracelet/lipgloss"
)

func keycap(t Theme, label string) string {
	return lipgloss.NewStyle().
		Foreground(t.Subtle).
		Background(t.SurfaceActive).
		Padding(0, 1).
		Render(label)
}

func truncateText(s string, max int) string {
	if max <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	if max == 1 {
		return "…"
	}
	return string(r[:max-1]) + "…"
}

func hairline(t Theme, width int) string {
	if width <= 0 {
		return ""
	}
	return lipgloss.NewStyle().Foreground(t.BorderColor).Render(strings.Repeat("─", width))
}

func sectionHeader(t Theme, title string, width int) string {
	label := lipgloss.NewStyle().Foreground(t.Subtle).Bold(true).Render(strings.ToUpper(title))
	fill := width - lipgloss.Width(label) - 1
	if fill < 0 {
		fill = 0
	}
	return lipgloss.JoinHorizontal(lipgloss.Bottom, label, " ", hairline(t, fill))
}

func shimmerText(t Theme, text string, frame int) string {
	runes := []rune(text)
	n := len(runes)
	if n == 0 {
		return ""
	}
	step := (frame / 2) % (n + 4)
	var sb strings.Builder
	for i, r := range runes {
		d := step - i
		var style lipgloss.Style
		switch {
		case d == 0:
			style = lipgloss.NewStyle().Foreground(t.Foreground).Bold(true)
		case d == 1:
			style = lipgloss.NewStyle().Foreground(t.Primary)
		case d == 2:
			style = lipgloss.NewStyle().Foreground(t.Secondary)
		default:
			style = lipgloss.NewStyle().Foreground(t.Subtle)
		}
		sb.WriteString(style.Render(string(r)))
	}
	return sb.String()
}

func renderMascotInline(pose mascot.Pose, t Theme) string {
	lines := strings.Split(pose.Art, "\n")
	// keep interior indentation AND leading blank lines: poses like grazing
	// rely on blank top lines to stay aligned with the standing body

	colored := lipgloss.NewStyle().Foreground(t.MascotColor)
	var sb strings.Builder
	for _, line := range lines {
		sb.WriteString(colored.Render(strings.TrimRight(line, " ")))
		sb.WriteString("\n")
	}
	return strings.TrimRight(sb.String(), "\n")
}
