package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

func renderMarkdown(content string, t Theme, width int) string {
	var sb strings.Builder
	lines := strings.Split(content, "\n")
	inCodeBlock := false
	codeLang := ""
	var codeBuf strings.Builder

	codeWidth := width - 4
	if codeWidth < 20 {
		codeWidth = 20
	}

	flushCodeBlock := func() {
		if codeBuf.Len() == 0 {
			codeLang = ""
			return
		}
		if codeLang != "" {
			chip := lipgloss.NewStyle().
				Foreground(t.Subtle).
				Background(t.Surface).
				Padding(0, 1).
				Render(codeLang)
			sb.WriteString(chip)
			sb.WriteString("\n")
		}
		code := lipgloss.NewStyle().
			Foreground(t.Foreground).
			Background(t.Background).
			Padding(0, 2).
			Width(codeWidth).
			Render(highlightCode(codeLang, strings.TrimRight(codeBuf.String(), "\n"), t))
		sb.WriteString(code)
		sb.WriteString("\n")
		codeBuf.Reset()
		codeLang = ""
	}

	inline := func(s string) string {
		boldStyle := lipgloss.NewStyle().Bold(true).Foreground(t.Foreground)
		italicStyle := lipgloss.NewStyle().Italic(true).Foreground(t.Subtle)
		codeStyle := lipgloss.NewStyle().
			Foreground(t.Accent).
			Background(t.SurfaceActive).
			Padding(0, 1)

		s = replaceBetween(s, "**", "**", boldStyle)
		s = replaceBetween(s, "_", "_", italicStyle)
		s = replaceBetween(s, "`", "`", codeStyle)
		return s
	}

	hrWidth := width - 8
	if hrWidth < 12 {
		hrWidth = 12
	}

	for i := 0; i < len(lines); i++ {
		line := lines[i]

		if strings.HasPrefix(line, "```") {
			if inCodeBlock {
				flushCodeBlock()
				inCodeBlock = false
			} else {
				inCodeBlock = true
				codeLang = strings.TrimSpace(strings.TrimPrefix(line, "```"))
			}
			continue
		}

		if inCodeBlock {
			codeBuf.WriteString(line)
			codeBuf.WriteString("\n")
			continue
		}

		trimmed := strings.TrimSpace(line)

		if strings.HasPrefix(trimmed, "|") && i+1 < len(lines) && isTableSeparator(lines[i+1]) {
			tableRows := []string{line, lines[i+1]}
			j := i + 2
			for j < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[j]), "|") {
				tableRows = append(tableRows, lines[j])
				j++
			}
			sb.WriteString("\n")
			sb.WriteString(renderTable(tableRows, t, width))
			sb.WriteString("\n")
			i = j - 1
			continue
		}

		if trimmed == "---" || trimmed == "***" || trimmed == "___" {
			sb.WriteString(hairline(t, hrWidth))
			sb.WriteString("\n")
			continue
		}

		if trimmed == "" {
			sb.WriteString("\n")
			continue
		}

		if strings.HasPrefix(trimmed, "### ") {
			sb.WriteString("\n")
			sb.WriteString(lipgloss.NewStyle().Bold(true).Foreground(t.Subtle).Render(trimmed[4:]))
			sb.WriteString("\n")
			continue
		}
		if strings.HasPrefix(trimmed, "## ") {
			sb.WriteString("\n")
			sb.WriteString(lipgloss.NewStyle().Bold(true).Foreground(t.Foreground).Render(trimmed[3:]))
			sb.WriteString("\n")
			continue
		}
		if strings.HasPrefix(trimmed, "# ") {
			sb.WriteString("\n")
			sb.WriteString(lipgloss.NewStyle().Bold(true).Foreground(t.Primary).Render(trimmed[2:]))
			sb.WriteString("\n\n")
			continue
		}

		if trimmed == ">" || strings.HasPrefix(trimmed, "> ") {
			text := strings.TrimSpace(strings.TrimPrefix(trimmed, ">"))
			quoted := lipgloss.NewStyle().
				Foreground(t.Subtle).
				Border(lipgloss.NormalBorder(), false, false, false, true).
				BorderForeground(t.BorderColor).
				PaddingLeft(1).
				Render(inline(text))
			sb.WriteString(quoted)
			sb.WriteString("\n")
			continue
		}

		indent := len(line) - len(strings.TrimLeft(line, " "))

		if strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ") {
			pad := strings.Repeat("  ", 1+indent/2)
			bullet := lipgloss.NewStyle().Foreground(t.Accent).Render("•")
			sb.WriteString(pad + bullet + " " + inline(trimmed[2:]))
			sb.WriteString("\n")
			continue
		}

		if num, rest, ok := splitOrdered(trimmed); ok {
			pad := strings.Repeat("  ", 1+indent/2)
			numRendered := lipgloss.NewStyle().Foreground(t.Accent).Render(num + ".")
			sb.WriteString(pad + numRendered + " " + inline(rest))
			sb.WriteString("\n")
			continue
		}

		sb.WriteString(lipgloss.NewStyle().Foreground(t.Foreground).Render(inline(line)))
		sb.WriteString("\n")
	}

	flushCodeBlock()
	return sb.String()
}

func splitOrdered(s string) (num, rest string, ok bool) {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 0 || i+1 >= len(s) || s[i] != '.' || s[i+1] != ' ' {
		return "", "", false
	}
	return s[:i], s[i+2:], true
}

func replaceBetween(text, start, end string, style lipgloss.Style) string {
	result := text
	for {
		si := strings.Index(result, start)
		if si == -1 {
			break
		}
		ei := strings.Index(result[si+len(start):], end)
		if ei == -1 {
			break
		}
		ei += si + len(start)

		inner := result[si+len(start) : ei]
		before := result[:si]
		after := result[ei+len(end):]

		result = before + style.Render(inner) + after
	}
	return result
}

// splitTableRow splits a markdown table row (e.g. "| a | b |") into trimmed
// cells, dropping the leading/trailing pipes.
func splitTableRow(line string) []string {
	line = strings.TrimSpace(line)
	line = strings.TrimPrefix(line, "|")
	line = strings.TrimSuffix(line, "|")
	parts := strings.Split(line, "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

// isTableSeparator reports whether a line looks like a markdown table's
// header/body separator row, e.g. "| --- | :---: |".
func isTableSeparator(line string) bool {
	t := strings.TrimSpace(line)
	if !strings.HasPrefix(t, "|") || !strings.HasSuffix(t, "|") {
		return false
	}
	inner := strings.Trim(t, "|")
	if inner == "" || !strings.Contains(inner, "-") {
		return false
	}
	for _, r := range inner {
		if r != '-' && r != ':' && r != '|' && r != ' ' {
			return false
		}
	}
	return true
}

func padRunes(s string, w int) string {
	r := []rune(s)
	for len(r) < w {
		r = append(r, ' ')
	}
	return string(r)
}

// renderTable renders a markdown table (header, separator, and body rows)
// into a box-drawn, column-aligned block.
func renderTable(rows []string, t Theme, width int) string {
	var header []string
	var data [][]string
	for i, r := range rows {
		if i == 1 && isTableSeparator(r) {
			continue
		}
		cells := splitTableRow(r)
		if i == 0 {
			header = cells
		} else {
			data = append(data, cells)
		}
	}

	cols := len(header)
	for _, d := range data {
		if len(d) > cols {
			cols = len(d)
		}
	}
	if cols == 0 {
		return ""
	}

	avail := width - 6
	if avail < 12 {
		avail = 12
	}
	colW := avail / cols
	if colW < 6 {
		colW = 6
	}

	renderCells := func(cells []string, headerRow bool) string {
		var sb strings.Builder
		sb.WriteString("│")
		for c := 0; c < cols; c++ {
			val := ""
			if c < len(cells) {
				val = cells[c]
			}
			val = truncateText(val, colW)
			style := lipgloss.NewStyle().Foreground(t.Foreground)
			if headerRow {
				style = lipgloss.NewStyle().Foreground(t.Primary).Bold(true)
			}
			sb.WriteString(" ")
			sb.WriteString(style.Render(padRunes(val, colW)))
			sb.WriteString(" ")
			sb.WriteString("│")
		}
		return sb.String()
	}

	border := func(left, mid, right string) string {
		var sb strings.Builder
		sb.WriteString(left)
		for c := 0; c < cols; c++ {
			sb.WriteString(strings.Repeat("─", colW+2))
			if c < cols-1 {
				sb.WriteString(mid)
			}
		}
		sb.WriteString(right)
		return sb.String()
	}

	borderStyle := lipgloss.NewStyle().Foreground(t.BorderColor)

	var sb strings.Builder
	sb.WriteString(borderStyle.Render(border("┌", "┬", "┐")))
	sb.WriteString("\n")
	sb.WriteString(renderCells(header, true))
	sb.WriteString("\n")
	sb.WriteString(borderStyle.Render(border("├", "┼", "┤")))
	sb.WriteString("\n")
	for _, d := range data {
		sb.WriteString(renderCells(d, false))
		sb.WriteString("\n")
	}
	sb.WriteString(borderStyle.Render(border("└", "┴", "┘")))
	return sb.String()
}
