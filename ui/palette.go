package ui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Command palette: a fuzzy menu over slash commands and common actions,
// opened with ctrl+p. Items with a run func execute on enter; the rest fill
// the composer with a command skeleton (e.g. "/search ") for arg completion.

type paletteItem struct {
	id   string // unique key/command label shown in the list
	desc string // one-line explanation
	fill string // command text to drop into the composer ("" = run)
	run  func(a *App) tea.Cmd
}

func paletteList() []paletteItem {
	return []paletteItem{
		{id: "/model", desc: "switch model (opens the picker)", run: func(a *App) tea.Cmd { return a.cmdSwitchModel(nil) }},
		{id: "/theme", desc: "cycle theme"},
		{id: "/clear", desc: "start a new chat", run: func(a *App) tea.Cmd { a.newChat(); a.input.SetValue(""); return nil }},
		{id: "/regenerate", desc: "redo the last reply (ctrl+r)", run: func(a *App) tea.Cmd { return a.regenerate() }},
		{id: "/edit", desc: "edit the last message", run: func(a *App) tea.Cmd { return a.editLastMessage() }},
		{id: "/help", desc: "toggle the help panel", run: func(a *App) tea.Cmd { a.showHelp = true; a.modalScroll = 0; a.refreshChatView(); return nil }},
		{id: "/sessions", desc: "browse saved sessions", run: func(a *App) tea.Cmd {
			a.state = stateSessions
			a.sessionCursor = 0
			a.sessionDeleteArmed = false
			a.sessionSearch = false
			a.sessionQuery = ""
			a.modalScroll = 0
			return nil
		}},
		{id: "/save", desc: "save the current session", fill: "/save "},
		{id: "/export", desc: "save the whole chat as markdown", fill: "/export "},
		{id: "/paste", desc: "attach the clipboard image", run: func(a *App) tea.Cmd { return a.cmdPaste(nil) }},
		{id: "/ps", desc: "models loaded in memory (RAM/VRAM)", run: func(a *App) tea.Cmd { return a.cmdPs(nil) }},
		{id: "/version", desc: "PrettyLama and ollama server versions", run: func(a *App) tea.Cmd { return a.cmdVersion(nil) }},
		{id: "/mcp", desc: "MCP servers: status, reload, tools", run: func(a *App) tea.Cmd { return a.cmdMCP(nil) }},
		{id: "/apikey", desc: "save or clear the Ollama API key", fill: "/apikey "},
		{id: "/find", desc: "find text in the chat (ctrl+f)", run: func(a *App) tea.Cmd { a.openTranscriptSearch(); return nil }},
		{id: "/copy", desc: "copy the last reply", run: func(a *App) tea.Cmd { a.copyLastAssistant(); return nil }},
		{id: "/agent", desc: "toggle coding-agent mode (ctrl+a)", run: func(a *App) tea.Cmd { return a.cmdAgent(nil) }},
		{id: "/search", desc: "web search", fill: "/search "},
		{id: "/file", desc: "attach a file", fill: "/file "},
		{id: "/remote", desc: "switch ollama server", fill: "/remote "},
		{id: "/pull", desc: "download a model", fill: "/pull "},
		{id: "/delete", desc: "remove a local model", fill: "/delete "},
		{id: "/show", desc: "model details", fill: "/show "},
		{id: "/usage", desc: "session token totals", fill: "/usage "},
		{id: "/system", desc: "set the system prompt", fill: "/system "},
		{id: "/ctx", desc: "context window / keep-alive", fill: "/ctx "},
		{id: "/compact", desc: "summarize the transcript", fill: "/compact "},
		{id: "/plan", desc: "plan mode for the agent (ctrl+l)", fill: "/plan "},
		{id: "/skill", desc: "load a skill", fill: "/skill "},
		{id: "/think", desc: "enable the reasoning phase", run: func(a *App) tea.Cmd { a.noThink = false; a.refreshChatView(); return nil }},
		{id: "/nothink", desc: "disable the reasoning phase", run: func(a *App) tea.Cmd { a.noThink = true; a.refreshChatView(); return nil }},
		{id: "/voice", desc: "toggle voice mode", run: func(a *App) tea.Cmd { return a.cmdVoice(nil) }},
		{id: "/select", desc: "toggle mouse text selection", run: func(a *App) tea.Cmd { return a.toggleSelectMode() }},
		{id: "/quit", desc: "quit PrettyLama", run: func(a *App) tea.Cmd { a.stopVoiceActivity(); a.closeMCP(); return tea.Quit }},
	}
}

// fuzzyMatch reports whether query matches s as an ordered subsequence
// (case-insensitive) — the same style of matching the file search uses.
func fuzzyMatch(query, s string) bool {
	query = strings.ToLower(query)
	s = strings.ToLower(s)
	i := 0
	for _, r := range query {
		idx := strings.IndexRune(s[i:], r)
		if idx < 0 {
			return false
		}
		i += idx + 1
	}
	return true
}

// openPalette resets the palette to show every item.
func (a *App) openPalette() {
	a.paletteOpen = true
	a.paletteQuery = ""
	a.paletteCursor = 0
	a.filterPalette()
}

func (a *App) filterPalette() {
	all := paletteList()
	if a.paletteQuery == "" {
		a.paletteMatches = all
	} else {
		a.paletteMatches = nil
		for _, it := range all {
			if fuzzyMatch(a.paletteQuery, it.id) || fuzzyMatch(a.paletteQuery, it.desc) {
				a.paletteMatches = append(a.paletteMatches, it)
			}
		}
	}
	if a.paletteCursor >= len(a.paletteMatches) {
		a.paletteCursor = len(a.paletteMatches) - 1
	}
	if a.paletteCursor < 0 {
		a.paletteCursor = 0
	}
}

// handlePaletteKeys drives the palette while it is open. Returns (handled);
// enter executes the selection, esc closes, typing filters.
func (a *App) handlePaletteKeys(msg tea.KeyMsg) (tea.Cmd, bool) {
	switch msg.String() {
	case "esc":
		a.paletteOpen = false
		a.refreshChatView()
		return nil, true
	case "up":
		if a.paletteCursor > 0 {
			a.paletteCursor--
		}
		return nil, true
	case "down":
		if a.paletteCursor < len(a.paletteMatches)-1 {
			a.paletteCursor++
		}
		return nil, true
	case "enter":
		if len(a.paletteMatches) == 0 {
			return nil, true
		}
		return a.executePaletteItem(a.paletteMatches[a.paletteCursor]), true
	case "backspace":
		if len(a.paletteQuery) > 0 {
			runes := []rune(a.paletteQuery)
			a.paletteQuery = string(runes[:len(runes)-1])
			a.filterPalette()
		}
		return nil, true
	default:
		if s, ok := isPrintableSearchKey(msg); ok {
			a.paletteQuery += s
			a.filterPalette()
			return nil, true
		}
	}
	return nil, false
}

func (a *App) executePaletteItem(it paletteItem) tea.Cmd {
	a.paletteOpen = false
	a.refreshChatView()
	if it.run != nil {
		return it.run(a)
	}
	if it.fill != "" {
		a.input.SetValue(it.fill)
		a.input.CursorEnd()
	}
	return nil
}

// renderPalette draws the command palette as a centered modal.
func (a *App) renderPalette(t Theme) string {
	w, _ := a.modalSize()

	cursor := "▏"
	if (a.mascotFrame/6)%2 == 1 {
		cursor = " "
	}
	queryContent := "❯ " + a.paletteQuery +
		lipgloss.NewStyle().Foreground(t.Accent).Render(cursor)
	queryBox := lipgloss.NewStyle().
		Foreground(t.Foreground).
		Background(t.Surface).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(t.Primary).
		Padding(0, 1).
		Width(w - 2).
		Render(queryContent)

	var rows strings.Builder
	if len(a.paletteMatches) == 0 {
		rows.WriteString(lipgloss.NewStyle().Foreground(t.Subtle).
			Render("no matches for " + a.paletteQuery))
		rows.WriteString("\n")
	}
	const window = 10
	top := a.paletteCursor - window/2
	if top+window > len(a.paletteMatches) {
		top = len(a.paletteMatches) - window
	}
	if top < 0 {
		top = 0
	}
	for i := top; i < len(a.paletteMatches) && i < top+window; i++ {
		it := a.paletteMatches[i]
		sel := i == a.paletteCursor
		marker := "  "
		idStyle := lipgloss.NewStyle().Foreground(t.Foreground)
		if sel {
			marker = lipgloss.NewStyle().Foreground(t.Accent).Render("❯ ")
			idStyle = lipgloss.NewStyle().Foreground(t.Primary).Bold(true)
		}
		id := idStyle.Render(it.id)
		desc := lipgloss.NewStyle().Foreground(t.Subtle).Render(it.desc)
		row := lipgloss.JoinHorizontal(lipgloss.Bottom, marker, id, "  ", desc)
		if sel {
			row = lipgloss.NewStyle().Background(t.SurfaceActive).Padding(0, 1).Width(w - 2).Render(row)
		} else {
			row = lipgloss.NewStyle().Padding(0, 1).Width(w - 2).Render(row)
		}
		rows.WriteString(row)
		rows.WriteString("\n")
	}

	footer := lipgloss.NewStyle().Foreground(t.Subtle).
		Render("type to filter · ↑↓ select · enter run · esc close")
	body := lipgloss.JoinVertical(lipgloss.Left, queryBox, "", rows.String(), footer)

	return a.renderModal(t, "Commands", body)
}
