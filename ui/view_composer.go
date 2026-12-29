package ui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// The prompt composer: styling, auto-growing height and the input area.

// styleComposer applies the active theme to the multiline composer's
// focused styles. Called on every render so live theme changes apply.
func (a *App) styleComposer(t Theme) {
	a.input.FocusedStyle.Base = lipgloss.NewStyle()
	a.input.FocusedStyle.Text = lipgloss.NewStyle().Foreground(t.Foreground)
	a.input.FocusedStyle.Prompt = lipgloss.NewStyle().Foreground(t.Accent)
	a.input.FocusedStyle.Placeholder = lipgloss.NewStyle().Foreground(t.Subtle)
	a.input.FocusedStyle.CursorLine = lipgloss.NewStyle().Background(t.Surface)
	a.input.FocusedStyle.LineNumber = lipgloss.NewStyle().Foreground(t.Subtle)
}

// growComposer auto-sizes the composer to the draft: one prompt row at rest,
// growing only while the draft actually spans more rows, capped at 6 so long
// drafts never crowd out the transcript.
func (a *App) growComposer() {
	h := a.composerRows()
	if h != a.composerH {
		a.input.SetHeight(h)
		a.composerH = h
		// The editor only scrolls its viewport to keep the cursor in
		// view — never back up — so right after a height change the window
		// can still sit where the shorter composer scrolled it, showing
		// end-of-buffer rows under the cursor instead of the draft's
		// earlier lines. A wheel-up nudge runs the editor's own scroll
		// (clamped at the top); the editor re-checks the cursor position on
		// the way out.
		var cmd tea.Cmd
		a.input, cmd = a.input.Update(tea.MouseMsg{
			Action: tea.MouseActionPress,
			Button: tea.MouseButtonWheelUp,
		})
		_ = cmd
	}
}

// composerRows estimates how many display rows the draft needs. The textarea
// soft-wraps each logical line at its content width (Width() already excludes
// the prompt), so a long paragraph needs as many rows as it wraps to — the
// old logical-line count left a wrapped draft squeezed into fewer rows.
func (a *App) composerRows() int {
	w := a.input.Width()
	if w < 1 {
		w = 1
	}
	rows := 0
	for _, line := range strings.Split(a.input.Value(), "\n") {
		n := (lipgloss.Width(line) + w - 1) / w
		if n < 1 {
			n = 1
		}
		rows += n
	}
	if rows < 1 {
		rows = 1
	}
	if rows > 6 {
		rows = 6
	}
	return rows
}

func (a *App) renderInputArea(t Theme) string {
	if a.voiceMode {
		return a.renderVoiceArea(t)
	}

	a.styleComposer(t)
	a.growComposer()

	body := ""
	if tray := a.renderPendingTray(t); tray != "" {
		body += tray + "\n"
	}
	if popup := a.renderMentionPopup(t); popup != "" {
		body += popup + "\n"
	}
	body += a.input.View()

	return lipgloss.NewStyle().
		Border(lipgloss.NormalBorder(), true, false, false, false).
		BorderForeground(t.BorderColor).
		Padding(0, 2).
		Width(a.width).
		Render(body)
}
