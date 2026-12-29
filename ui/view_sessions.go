package ui

import (
	"strconv"
	"strings"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"
	"github.com/CuriouzK0d3r/PrettyLama/storage"

	"github.com/charmbracelet/lipgloss"
)

// renderSessions floats the saved-session list over the live chat in a
// centered modal (scrollable with pgup/pgdn when long).
func (a *App) renderSessions(t Theme) string {
	a.renderChat(t)
	return a.renderModal(t, "Sessions", a.renderSessionsBody(t))
}

func (a *App) renderSessionsBody(t Theme) string {
	w, _ := a.modalSize()
	sessions := a.visibleSessions()

	var list strings.Builder
	if a.sessionSearch {
		cursor := "▏"
		if (a.mascotFrame/6)%2 == 1 {
			cursor = " "
		}
		label := lipgloss.NewStyle().Foreground(t.Accent).
			Render("❯ " + a.sessionQuery + cursor)
		matches := lipgloss.NewStyle().Foreground(t.Subtle).
			Render(strconv.Itoa(len(sessions)) + " matches")
		list.WriteString(lipgloss.JoinHorizontal(lipgloss.Bottom, label, "  ", matches))
		list.WriteString("\n\n")
	}
	if len(sessions) == 0 {
		if a.sessionQuery != "" {
			list.WriteString(lipgloss.NewStyle().Foreground(t.Subtle).
				Render("no sessions match — esc clears the search"))
		} else {
			list.WriteString(lipgloss.NewStyle().Foreground(t.Subtle).
				Render("no saved sessions yet — press ctrl+s (or /save) to save one"))
		}
		list.WriteString("\n")
	} else {
		for i, s := range sessions {
			list.WriteString(a.renderSessionRow(t, s, i == a.sessionCursor, w))
			list.WriteString("\n")
		}
	}

	hints := "↑↓ select · enter restore · / search · p pin · d delete · esc back"
	if a.sessionSearch {
		hints = "type to filter (title + content) · ↑↓ select · enter restore · esc clear search"
	}
	if a.sessionDeleteArmed {
		hints = "delete this session?  y confirm · n/esc cancel"
	}
	hintRow := lipgloss.NewStyle().Foreground(t.Subtle).Render(hints)

	return lipgloss.JoinVertical(lipgloss.Left, list.String(), "", hintRow)
}

func (a *App) renderSessionRow(t Theme, s storage.Session, selected bool, rowW int) string {
	marker := "  "
	previewStyle := lipgloss.NewStyle().Foreground(t.Subtle)
	if selected {
		marker = lipgloss.NewStyle().Foreground(t.Accent).Render("❯ ")
		previewStyle = lipgloss.NewStyle().Foreground(t.Foreground)
	}

	title := s.Title
	if title == "" {
		title = storage.DeriveSessionTitle(s.Messages)
	}
	if title == "" {
		title = "untitled chat"
	}
	pin := ""
	if s.Pinned {
		pin = lipgloss.NewStyle().Foreground(t.Secondary).Render("📌 ")
	}
	head := lipgloss.JoinHorizontal(lipgloss.Bottom, marker, pin,
		lipgloss.NewStyle().Foreground(t.Primary).Bold(true).
			Render(truncateText(title, 40)))

	model := lipgloss.NewStyle().Foreground(t.Subtle).
		Render(truncateText(s.Model, 24))
	when := lipgloss.NewStyle().Foreground(t.Subtle).
		Render(ollama.FormatTimeAgo(s.UpdatedAt))
	count := lipgloss.NewStyle().Foreground(t.Subtle).
		Render(fmtMsgCount(len(s.Messages)))

	meta := lipgloss.JoinHorizontal(lipgloss.Bottom, model, "  ", when, "  ", count)
	line := lipgloss.JoinVertical(lipgloss.Left,
		lipgloss.JoinHorizontal(lipgloss.Bottom, head, "  ", meta),
		previewStyle.Render(truncateText(sessionPreview(s.Messages), rowW-8)))

	if selected {
		return lipgloss.NewStyle().
			Background(t.SurfaceActive).
			Padding(0, 1).
			Width(rowW).
			Render(line)
	}
	return lipgloss.NewStyle().Padding(0, 1).Width(rowW).Render(line)
}

func sessionPreview(msgs []ollama.Message) string {
	for _, m := range msgs {
		if m.Role == "user" {
			return strings.TrimSpace(m.Content)
		}
	}
	if len(msgs) > 0 {
		return strings.TrimSpace(msgs[0].Content)
	}
	return ""
}

func fmtMsgCount(n int) string {
	if n == 1 {
		return "1 msg"
	}
	return strconv.Itoa(n) + " msgs"
}
