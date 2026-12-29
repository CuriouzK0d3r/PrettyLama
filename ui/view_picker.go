package ui

import (
	"fmt"
	"strings"

	"github.com/CuriouzK0d3r/PrettyLama/mascot"
	"github.com/CuriouzK0d3r/PrettyLama/ollama"

	"github.com/charmbracelet/lipgloss"
)

func (a *App) renderLoading(t Theme) string {
	a.spinner.Style = lipgloss.NewStyle().Foreground(t.Accent)

	title := lipgloss.NewStyle().Foreground(t.Primary).Bold(true).Render("PrettyLama")
	sub := lipgloss.NewStyle().Foreground(t.Subtle).Render("connecting to ollama…")

	barW := 24
	pos := (a.mascotFrame / 2) % (barW + 1)
	bar := ""
	for i := 0; i < barW; i++ {
		if i < pos {
			bar += lipgloss.NewStyle().Foreground(t.Primary).Render("━")
		} else {
			bar += lipgloss.NewStyle().Foreground(t.BorderColor).Render("─")
		}
	}

	fact := lipgloss.NewStyle().Foreground(t.Subtle).Render("💡 " + ollama.RandomLlamaFact())

	header := lipgloss.JoinHorizontal(lipgloss.Bottom, a.spinner.View(), " ", title)

	return lipgloss.Place(a.width, a.height, lipgloss.Center, lipgloss.Center,
		lipgloss.JoinVertical(lipgloss.Center,
			header,
			sub,
			"",
			bar,
			"",
			fact,
		))
}

func (a *App) renderModelPicker(t Theme) string {
	brand := lipgloss.JoinHorizontal(lipgloss.Bottom,
		lipgloss.NewStyle().Foreground(t.MascotColor).Render("🦙"),
		lipgloss.NewStyle().Foreground(t.Foreground).Bold(true).Render(" PrettyLama"),
	)
	subtitle := lipgloss.NewStyle().Foreground(t.Subtle).Render("select a model to start chatting")
	if a.pickerNotice != "" {
		subtitle = lipgloss.NewStyle().Foreground(t.Error).Render(truncateText(a.pickerNotice, a.width-4))
	}

	searchW := 46
	if a.width-10 < searchW {
		searchW = a.width - 10
	}
	if searchW < 20 {
		searchW = 20
	}

	cursor := "▏"
	if (a.mascotFrame/6)%2 == 1 {
		cursor = " "
	}
	searchContent := "🔍 " + truncateText(a.searchInput, searchW-8) +
		lipgloss.NewStyle().Foreground(t.Accent).Render(cursor)
	searchBox := lipgloss.NewStyle().
		Foreground(t.Foreground).
		Background(t.Surface).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(t.BorderColor).
		Padding(0, 1).
		Width(searchW).
		Render(searchContent)

	rowW := a.width - 8
	if rowW < 34 {
		rowW = 34
	}
	// JoinVertical(Left) would pin the search box to the body's left edge;
	// center it on the same axis as the rows so the picker reads balanced.
	searchBox = lipgloss.PlaceHorizontal(rowW, lipgloss.Center, searchBox)

	var localIdx, cloudIdx []int
	for _, idx := range a.filteredIdx {
		if ollama.FormatSize(a.models[idx].Size) == "cloud" {
			cloudIdx = append(cloudIdx, idx)
		} else {
			localIdx = append(localIdx, idx)
		}
	}

	selIdx := -1
	if len(a.filteredIdx) > 0 {
		selIdx = a.filteredIdx[a.cursor]
	}

	renderSection := func(title string, idxs []int) string {
		if len(idxs) == 0 {
			return ""
		}
		var sb strings.Builder
		sb.WriteString(sectionHeader(t, fmt.Sprintf("%s · %d", title, len(idxs)), rowW))
		sb.WriteString("\n")
		for _, idx := range idxs {
			m := a.models[idx]
			size := ollama.FormatSize(m.Size)
			sb.WriteString(a.renderModelRow(t, ollama.FormatModelName(m.Name), size, idx == selIdx, rowW))
			sb.WriteString("\n")
		}
		return sb.String()
	}

	listContent := renderSection("local models", localIdx)
	if c := renderSection("cloud models", cloudIdx); c != "" {
		if listContent != "" {
			listContent += "\n"
		}
		listContent += c
	}
	if listContent == "" {
		msg := "no models found — try `ollama pull <model>`"
		if len(a.models) == 0 {
			msg = "no models — is ollama running at " + ollama.BaseURL +
				"? type /remote <host> here to switch server"
		}
		listContent = lipgloss.NewStyle().
			Foreground(t.Subtle).
			Padding(0, 1).
			Render(msg)
	}

	stats := lipgloss.NewStyle().Foreground(t.Subtle).Render(
		fmt.Sprintf("%d models · %d local · %d cloud",
			len(a.models), countLocal(a.models), countCloud(a.models)))

	hints := lipgloss.NewStyle().Foreground(t.Subtle).Render(
		"↑↓ wheel select · enter confirm · type to filter · /remote <host> switch server · esc clear")

	body := lipgloss.JoinVertical(lipgloss.Left,
		brand,
		subtitle,
		"",
		searchBox,
		"",
		listContent,
		"",
		stats,
		hints,
	)

	return lipgloss.PlaceHorizontal(a.width, lipgloss.Center, body)
}

func (a *App) renderModelRow(t Theme, name string, size string, selected bool, rowW int) string {
	marker := "  "
	nameStyle := lipgloss.NewStyle().Foreground(t.Foreground)
	if selected {
		marker = lipgloss.NewStyle().Foreground(t.Accent).Render("❯ ")
		nameStyle = lipgloss.NewStyle().Foreground(t.Primary).Bold(true)
	}

	badge := lipgloss.NewStyle().
		Foreground(t.Subtle).
		Background(t.Surface).
		Padding(0, 1).
		Render(size)

	nameW := rowW - lipgloss.Width(badge) - 8
	if nameW < 8 {
		nameW = 8
	}
	nameText := nameStyle.Render(truncateText(name, nameW))

	pad := rowW - 2 - lipgloss.Width(marker) - lipgloss.Width(nameText) - lipgloss.Width(badge)
	if pad < 1 {
		pad = 1
	}

	row := lipgloss.JoinHorizontal(lipgloss.Bottom,
		marker, nameText, strings.Repeat(" ", pad), badge,
	)

	if selected {
		return lipgloss.NewStyle().
			Background(t.SurfaceActive).
			Padding(0, 1).
			Width(rowW).
			Render(row)
	}
	return lipgloss.NewStyle().Padding(0, 1).Width(rowW).Render(row)
}

func countLocal(models []ollama.Model) int {
	n := 0
	for _, m := range models {
		if ollama.FormatSize(m.Size) != "cloud" {
			n++
		}
	}
	return n
}

func countCloud(models []ollama.Model) int {
	n := 0
	for _, m := range models {
		if ollama.FormatSize(m.Size) == "cloud" {
			n++
		}
	}
	return n
}

func (a *App) renderError(t Theme) string {
	pose := mascot.GetPose(mascot.MoodShocked)
	mascotRender := renderMascotInline(pose, t)

	lines := []string{
		lipgloss.NewStyle().Foreground(t.Error).Bold(true).Render("⚠ " + a.errorMsg),
		"",
		lipgloss.NewStyle().Foreground(t.Subtle).Render("ollama server: " + ollama.BaseURL),
	}

	if a.errorConn {
		// A failed connection doubles as a host prompt so a wrong remote URL
		// can be fixed without leaving the screen.
		a.styleComposer(t)
		a.input.ShowLineNumbers = false

		boxW := a.width - 8
		if boxW < 28 {
			boxW = 28
		}
		a.input.SetWidth(boxW - 4)
		inputBox := lipgloss.NewStyle().
			Foreground(t.Foreground).
			Background(t.Surface).
			Border(lipgloss.RoundedBorder()).
			BorderForeground(t.BorderColor).
			Padding(0, 1).
			Width(boxW).
			Render(a.input.View())

		lines = append(lines,
			"",
			lipgloss.NewStyle().Foreground(t.Subtle).Render("new host:"),
			inputBox,
			"",
			lipgloss.NewStyle().Foreground(t.Subtle).
				Render("type the host and press enter · /remote reset · esc to skip"),
		)
	} else {
		lines = append(lines, "",
			lipgloss.NewStyle().Foreground(t.Subtle).Render("press enter or esc to go back"))
	}

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(t.Error).
		Padding(1, 2).
		Render(lipgloss.JoinVertical(lipgloss.Left, lines...))

	return lipgloss.Place(a.width, a.height, lipgloss.Center, lipgloss.Center,
		lipgloss.JoinVertical(lipgloss.Center, mascotRender, "", box),
	)
}
