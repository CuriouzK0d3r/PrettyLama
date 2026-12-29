package ui

import (
	"fmt"

	"github.com/CuriouzK0d3r/PrettyLama/mascot"
	"github.com/CuriouzK0d3r/PrettyLama/ollama"

	"github.com/charmbracelet/lipgloss"
)

func (a *App) renderWelcome() string {
	t := CurrentTheme
	pose := mascot.HeroPose(a.mascotFrame)
	mascotRender := renderMascotInline(pose, t)

	title := lipgloss.NewStyle().Foreground(t.Primary).Bold(true).Render("PrettyLama")
	sub := lipgloss.NewStyle().Foreground(t.Subtle).Render(
		fmt.Sprintf("chatting with %s — ask anything", a.chatModel))
	fact := lipgloss.NewStyle().Foreground(t.Subtle).Italic(true).
		Render("💡 " + ollama.RandomLlamaFact())
	hint := lipgloss.NewStyle().Foreground(t.Subtle).Render(
		"enter send · / commands · ctrl+h help · ctrl+v voice mode")

	block := lipgloss.JoinVertical(lipgloss.Center,
		"",
		mascotRender,
		"",
		title,
		sub,
		"",
		fact,
		"",
		"",
		hint,
	)

	return lipgloss.NewStyle().
		Width(a.viewWidth()).
		Align(lipgloss.Center).
		Render(block)
}
