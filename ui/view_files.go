package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/filepicker"
	"github.com/charmbracelet/lipgloss"
)

// filePickerStyles maps the current theme onto the file picker component so
// the embedded list matches the rest of the UI.
func filePickerStyles(t Theme) filepicker.Styles {
	s := filepicker.DefaultStyles()
	s.Cursor = lipgloss.NewStyle().Foreground(t.Accent)
	s.Selected = lipgloss.NewStyle().Foreground(t.Primary).Bold(true)
	s.Directory = lipgloss.NewStyle().Foreground(t.Secondary)
	s.File = lipgloss.NewStyle().Foreground(t.Foreground)
	s.DisabledFile = lipgloss.NewStyle().Foreground(t.Subtle)
	s.DisabledSelected = lipgloss.NewStyle().Foreground(t.Subtle)
	s.DisabledCursor = lipgloss.NewStyle().Foreground(t.Subtle)
	s.FileSize = lipgloss.NewStyle().Foreground(t.Subtle).Width(7).Align(lipgloss.Right)
	s.EmptyDirectory = lipgloss.NewStyle().Foreground(t.Subtle).PaddingLeft(2).
		SetString("Bummer. No Files Found.")
	return s
}

func (a *App) renderFilePicker(t Theme) string {
	brand := lipgloss.JoinHorizontal(lipgloss.Bottom,
		lipgloss.NewStyle().Foreground(t.MascotColor).Render("🦙"),
		lipgloss.NewStyle().Foreground(t.Foreground).Bold(true).Render(" PrettyLama"),
	)
	subtitle := lipgloss.NewStyle().Foreground(t.Subtle).Render(
		"attach files to your next message")

	// theme the embedded picker (styles are re-applied as themes cycle)
	a.filePicker.Styles = filePickerStyles(t)
	a.filePicker.Cursor = "❯"

	dir := lipgloss.NewStyle().Foreground(t.Accent).Render(
		"📂 " + truncateText(a.filePicker.CurrentDirectory, a.width-8))

	var list string
	if a.fpSearch {
		list = a.renderFileSearchList(t)
	} else {
		list = a.filePicker.View()
		if strings.Contains(list, "Bummer. No Files Found.") {
			list = lipgloss.NewStyle().Foreground(t.Subtle).PaddingLeft(2).
				Render("nothing attachable here")
		}
	}

	var tray string
	if len(a.pending) > 0 {
		chips := pendingChips(a.pending)
		// digit detach keys are live while browsing but not while the
		// fuzzy-search query is eating every keystroke
		suffix := "  (1-9 detach · 0 clear)"
		if a.fpSearch {
			suffix = fmt.Sprintf("  (%d attached)", len(a.pending))
		}
		hint := lipgloss.NewStyle().Foreground(t.Subtle).Render(suffix)
		tray = lipgloss.NewStyle().Foreground(t.Accent).Render(
			truncateText(chips, a.width-8-lipgloss.Width(hint))) + hint
	} else {
		tray = lipgloss.NewStyle().Foreground(t.Subtle).Render("nothing attached yet")
	}

	// the search overlay renders its own hints; the detach/attach hints
	// below only apply to plain browsing
	var hints string
	if !a.fpSearch {
		hints = lipgloss.NewStyle().Foreground(t.Subtle).Render(
			"↑↓ move · →/enter attach · ←/backspace up · / search · 1-9 detach · esc back to chat")
	}

	body := lipgloss.JoinVertical(lipgloss.Left,
		brand,
		subtitle,
		"",
		dir,
		"",
		list,
		"",
		tray,
		hints,
	)

	return lipgloss.PlaceHorizontal(a.width, lipgloss.Center, body)
}

// renderFileSearchList renders the fuzzy-search overlay: the query line,
// a status/count line, and the ranked matches filling the picker's height.
func (a *App) renderFileSearchList(t Theme) string {
	height := a.filePickerHeight()
	if height < 3 {
		height = 3
	}

	query := lipgloss.NewStyle().Foreground(t.Primary).Bold(true).Render(
		"🔍 /" + a.fpQuery + "▏")

	var status string
	switch {
	case a.fpWalkErr != "":
		status = lipgloss.NewStyle().Foreground(t.Subtle).Render("⚠ scan failed: " + a.fpWalkErr)
	case a.fpWalking:
		status = lipgloss.NewStyle().Foreground(t.Subtle).Render("scanning " + tildePath(a.fpWalkRoot) + "…")
	case a.fpQuery == "":
		status = lipgloss.NewStyle().Foreground(t.Subtle).Render(
			fmt.Sprintf("type to search %s (fuzzy) · %d files indexed", tildePath(a.fpWalkRoot), len(a.fpIndex)))
	default:
		noun := "matches"
		if len(a.fpMatches) == 1 {
			noun = "match"
		}
		status = lipgloss.NewStyle().Foreground(t.Subtle).Render(
			fmt.Sprintf("%d %s", len(a.fpMatches), noun))
	}

	// keep the selected row visible: a sliding window over the matches
	listHeight := height - 2 // query + status lines
	if listHeight < 1 {
		listHeight = 1
	}
	if a.fpCursor < a.fpTop {
		a.fpTop = a.fpCursor
	}
	if a.fpCursor >= a.fpTop+listHeight {
		a.fpTop = a.fpCursor - listHeight + 1
	}

	var sb strings.Builder
	if !a.fpWalking && a.fpQuery != "" && len(a.fpMatches) == 0 {
		sb.WriteString(lipgloss.NewStyle().Foreground(t.Subtle).Render("no matches"))
	}
	for i := a.fpTop; i < len(a.fpMatches) && i < a.fpTop+listHeight; i++ {
		hit := a.fpMatches[i]
		label := hit.rel + strings.Repeat(" ", max(0, 46-min(46, len(hit.rel))))
		size := humanSize(hit.size)
		size = strings.Repeat(" ", max(0, 9-len(size))) + size

		if i == a.fpCursor {
			sb.WriteString(lipgloss.NewStyle().Foreground(t.Accent).Render("❯ ") +
				lipgloss.NewStyle().Foreground(t.Primary).Bold(true).Render(label) +
				lipgloss.NewStyle().Foreground(t.Subtle).Render(size))
		} else {
			sb.WriteString(lipgloss.NewStyle().Foreground(t.Subtle).Render("  ") +
				lipgloss.NewStyle().Foreground(t.Foreground).Render(label) +
				lipgloss.NewStyle().Foreground(t.Subtle).Render(size))
		}
		sb.WriteString("\n")
	}
	// pad to the list height so the footer stays put
	for i := lipgloss.Height(sb.String()); i <= listHeight; i++ {
		sb.WriteString("\n")
	}

	searchHints := lipgloss.NewStyle().Foreground(t.Subtle).Render(
		"type to filter · ↑↓ move · enter attach · esc back to browse")

	return lipgloss.JoinVertical(lipgloss.Left, query, status, sb.String(), searchHints)
}
