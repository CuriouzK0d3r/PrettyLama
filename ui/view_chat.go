package ui

import (
	"fmt"
	"strings"

	"github.com/CuriouzK0d3r/PrettyLama/mascot"

	"github.com/charmbracelet/lipgloss"
)

// maxNoticeWidth caps transient status-line messages so they leave room for
// the input on narrow terminals.
const maxNoticeWidth = 56

func (a *App) renderChat(t Theme) string {
	statusBar := a.renderStatusBar(t)
	inputArea := a.renderInputArea(t)

	chromeH := lipgloss.Height(statusBar) + lipgloss.Height(inputArea)
	if chromeH != a.prevChromeH {
		atBottom := a.chatView.AtBottom()
		a.chatView.Height = a.height - chromeH
		if a.chatView.Height < 3 {
			a.chatView.Height = 3
		}
		if atBottom {
			a.chatView.GotoBottom()
		}
		a.prevChromeH = chromeH
	}

	base := lipgloss.JoinVertical(lipgloss.Left,
		statusBar,
		a.chatView.View(),
		inputArea,
	)

	// Centered overlays (help, palette, search, sessions, approvals) float
	// above the live chat on a dimmed backdrop.
	if a.showHelp {
		return a.renderModal(t, "Help", a.renderHelpBody(t))
	}
	if a.paletteOpen {
		return a.renderPalette(t)
	}
	if a.transcriptSearch {
		return a.renderTranscriptSearch(t)
	}
	return base
}

func (a *App) renderChatMessages() string {
	if len(a.messages) == 0 && !a.streaming && a.showWelcome {
		a.saveButtons = nil
		return a.renderWelcome()
	}

	var sb strings.Builder
	a.saveButtons = nil
	line := 0

	for i, msg := range a.messages {
		block := a.renderMessage(msg)
		if msg.Role == "assistant" {
			block = a.appendSaveButton(block, i, line)
		}
		block = a.centerTranscript(block)
		sb.WriteString(block)
		line += strings.Count(block, "\n")
	}

	if a.streaming {
		sb.WriteString(a.renderStreamingMessage())
	}

	if a.searching {
		sb.WriteString(a.renderSearchingMessage())
	}

	if a.streamErr != nil {
		sb.WriteString(lipgloss.NewStyle().
			Foreground(CurrentTheme.Error).
			Bold(true).
			PaddingLeft(2).
			Render("⚠ "+a.streamErr.Error()) + "\n")
	}

	return sb.String()
}

func (a *App) viewWidth() int {
	w := a.chatView.Width - a.chatView.Style.GetHorizontalFrameSize()
	if w > 0 {
		return w
	}
	return 76
}

// transcriptColLeft returns the content column where the centered
// transcript column (bubble plus its border) starts.
func (a *App) transcriptColLeft() int {
	return (a.viewWidth() - a.bubbleWidth() - 2) / 2
}

// centerTranscript centers a message block within the transcript column.
func (a *App) centerTranscript(block string) string {
	// PlaceHorizontal pads every line to the view width but turns trailing
	// empty lines into space-filled lines, consuming the block's closing
	// newlines. Preserve them so blocks keep their blank separator lines
	// and the next block (or the streaming message) starts on a fresh line.
	trailing := ""
	for strings.HasSuffix(block, "\n") {
		trailing += "\n"
		block = strings.TrimSuffix(block, "\n")
	}
	return lipgloss.PlaceHorizontal(a.viewWidth(), lipgloss.Center, block) + trailing
}

func (a *App) renderMessage(msg ChatMessage) string {
	t := CurrentTheme
	ts := lipgloss.NewStyle().Foreground(t.Subtle).Render(msg.Time.Format("15:04"))

	if msg.Role == "system" {
		return lipgloss.NewStyle().
			Width(a.viewWidth()).
			Align(lipgloss.Center).
			Foreground(t.Subtle).
			Italic(true).
			Render("◇ "+msg.Content) + "\n\n"
	}

	bw := a.bubbleWidth()

	if msg.Role == "search" {
		countLabel := fmt.Sprintf("%d results", len(msg.Results))
		label := lipgloss.JoinHorizontal(lipgloss.Bottom,
			lipgloss.NewStyle().Foreground(t.Accent).Render("🔍"),
			lipgloss.NewStyle().Foreground(t.Subtle).
				Render(" "+truncateText(msg.Content, bw-24)+" · "+countLabel+" · "+ts),
		)
		bubble := a.chatBubbleStyle("assistant", t, bw)
		return lipgloss.JoinVertical(lipgloss.Left,
			label,
			bubble.Render("\n"+a.renderSearchResults(msg, t, bw-6)),
		) + "\n\n"
	}

	bubble := a.chatBubbleStyle(msg.Role, t, bw)

	if msg.Role == "tool" {
		return a.renderToolResult(msg)
	}

	if msg.Role == "user" {
		label := lipgloss.JoinHorizontal(lipgloss.Bottom,
			lipgloss.NewStyle().Foreground(t.Accent).Bold(true).Render("You"),
			lipgloss.NewStyle().Foreground(t.Subtle).Render(" · "+ts),
		)
		var inner string
		if msg.Content != "" {
			inner = lipgloss.NewStyle().Foreground(t.Foreground).Render(msg.Content)
		}
		if cards := a.renderAttachmentCards(msg, t, bw-6); cards != "" {
			if inner != "" {
				inner += "\n\n"
			}
			inner += cards
		}
		block := lipgloss.JoinVertical(lipgloss.Right, label, bubble.Render(inner))
		return block + "\n\n"
	}

	pose := mascot.GetPose(mascot.DetectMood(msg.Content))
	label := lipgloss.JoinHorizontal(lipgloss.Bottom,
		lipgloss.NewStyle().Foreground(t.MascotColor).Render("🦙"),
		lipgloss.NewStyle().Foreground(t.Subtle).Render(" "+pose.Caption+" · "+ts),
	)

	var toolBlock string
	if len(msg.ToolCalls) > 0 {
		lines := make([]string, 0, len(msg.ToolCalls))
		for _, tc := range msg.ToolCalls {
			lines = append(lines, toolIcon(tc.Function.Name)+" "+toolCallSummary(tc))
		}
		toolBlock = lipgloss.NewStyle().Foreground(t.Primary).Render(strings.Join(lines, "\n"))
	}

	// a collapsed one-line summary of the model's reasoning phase
	var thinkBlock string
	if msg.Thinking != "" {
		thinkBlock = lipgloss.NewStyle().Foreground(t.Subtle).Italic(true).
			Render("💭 "+truncateText(msg.Thinking, a.bubbleWidth()-8)) + "\n"
	}

	content := renderMarkdown(msg.Content, t, bw)
	if toolBlock != "" {
		block := lipgloss.JoinVertical(lipgloss.Left, label, toolBlock, bubble.Render(content))
		if thinkBlock != "" {
			block = lipgloss.JoinVertical(lipgloss.Left, label, thinkBlock, toolBlock, bubble.Render(content))
		}
		return block + "\n\n"
	}
	block := lipgloss.JoinVertical(lipgloss.Left, label, bubble.Render(content))
	if thinkBlock != "" {
		block = lipgloss.JoinVertical(lipgloss.Left, label, thinkBlock, bubble.Render(content))
	}
	return block + "\n\n"
}

// renderTodoLines upgrades a todo_write tool result's "[x]"/"[ ]" line
// prefixes to ☑/☐ for display; other tool results pass through unchanged.
func renderTodoLines(msg ChatMessage) string {
	if msg.Name != "todo_write" || !strings.HasPrefix(msg.Content, "[") {
		return msg.Content
	}
	lines := strings.Split(msg.Content, "\n")
	for i, line := range lines {
		switch {
		case strings.HasPrefix(line, "[x] "):
			lines[i] = "☑ " + strings.TrimPrefix(line, "[x] ")
		case strings.HasPrefix(line, "[ ] "):
			lines[i] = "☐ " + strings.TrimPrefix(line, "[ ] ")
		}
	}
	return strings.Join(lines, "\n")
}

// renderToolResult draws a tool's returned data as a small dimmed block so the
// agent's file reads and listings are visible inline in the transcript.
func (a *App) renderToolResult(msg ChatMessage) string {
	t := CurrentTheme
	ts := lipgloss.NewStyle().Foreground(t.Subtle).Render(msg.Time.Format("15:04"))
	bw := a.bubbleWidth()

	name := msg.Name
	if name == "" {
		name = "tool"
	}
	label := lipgloss.JoinHorizontal(lipgloss.Bottom,
		lipgloss.NewStyle().Foreground(t.Secondary).Render(toolIcon(name)),
		lipgloss.NewStyle().Foreground(t.Subtle).Render(" "+name+" result · "+ts),
	)
	body := lipgloss.NewStyle().Foreground(t.Subtle).Render(renderTodoLines(msg))
	block := lipgloss.JoinVertical(lipgloss.Left, label, a.chatBubbleStyle("tool", t, bw).Render(body))
	return a.centerTranscript(block) + "\n\n"
}

func (a *App) bubbleWidth() int {
	w := a.viewWidth() - 6
	if w > 72 {
		w = 72
	}
	if w < 36 {
		w = 36
	}
	return w
}

// saveButtonLabel is the visible text of a response's save chip. Kept
// ASCII-only so the click hit-testing column math stays exact.
const saveButtonLabel = "save .md"

// appendSaveButton attaches a clickable save chip beneath an assistant
// bubble, right-aligned to the bubble's edge, and records its position
// (content line + column range) in a.saveButtons for mouse hit-testing.
func (a *App) appendSaveButton(block string, msgIdx, line int) string {
	t := CurrentTheme
	// The chip carries its own surface fill so it reads as a button even
	// though the transcript has no painted background (quiet foreground-
	// only styling left it near-invisible on dark terminals).
	chip := lipgloss.NewStyle().
		Foreground(t.Foreground).
		Background(t.Surface).
		Bold(true).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(t.BorderColor).
		Padding(0, 1).
		Render(saveButtonLabel)

	chipW := lipgloss.Width(chip)

	// Right-align the chip to the bubble's edge. PlaceHorizontal shifts
	// every line of the multi-line chip; prefixing plain spaces would only
	// move its first line and tear the box apart.
	btnBlock := lipgloss.PlaceHorizontal(a.bubbleWidth()+2, lipgloss.Right, chip)

	// renderMessage ends each message block with a blank separator line.
	body := strings.TrimSuffix(block, "\n\n")
	btnLine := line + strings.Count(body, "\n") + 1
	colStart := a.transcriptColLeft() + a.bubbleWidth() + 2 - chipW
	a.saveButtons = append(a.saveButtons, saveButtonHit{
		msgIdx:   msgIdx,
		line:     btnLine,
		lineEnd:  btnLine + lipgloss.Height(chip) - 1,
		colStart: colStart,
		colEnd:   colStart + chipW,
	})

	return body + "\n" + btnBlock + "\n\n"
}

// thinkingSummary collapses a raw reasoning phase into a single scannable
// line for the transcript (the full reasoning is only shown live while it
// streams).
func thinkingSummary(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return ""
	}
	if w := lipgloss.Width(s); w > 120 {
		return truncateText(s, 120)
	}
	return s
}

// toolIcon maps an agent tool name to a one-glyph icon for the transcript's
// tool timeline.
func toolIcon(name string) string {
	switch {
	case name == "read_file":
		return "📖"
	case name == "list_files":
		return "🗂"
	case name == "grep_files":
		return "🔎"
	case name == "glob":
		return "🗃"
	case name == "file_info":
		return "📄"
	case strings.HasPrefix(name, "git_"):
		return "🔀"
	case name == "web_search":
		return "🌐"
	case name == "fetch_url":
		return "🔗"
	case name == "write_file":
		return "✏️"
	case name == "edit_file":
		return "✂️"
	case name == "run_command":
		return "⚙️"
	case name == "todo_write":
		return "☑"
	default:
		return "🔧"
	}
}

func (a *App) chatBubbleStyle(role string, t Theme, w int) lipgloss.Style {
	bg := t.Surface
	if role == "user" {
		bg = t.SurfaceActive
	}

	s := lipgloss.NewStyle().
		Background(bg).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(bg).
		Padding(0, 2).
		Width(w)

	// user bubbles get a visible accent edge so reads-as-you-say; assistant
	// bubbles keep a quiet edge (primary while streaming)
	if role == "user" {
		s = s.BorderForeground(t.Primary)
	} else if a.streaming {
		s = s.BorderForeground(t.Primary)
	}

	return s
}

var thinkingPhrases = []string{
	"Thinking",
	"Pondering",
	"Ruminating",
	"Mulling it over",
	"Chewing on it",
	"Grazing for ideas",
	"Consulting the herd",
	"Weighing the options",
}

func (a *App) renderStreamingMessage() string {
	t := CurrentTheme
	pose := mascot.DancingPose(a.mascotFrame / 3)
	mascotRender := renderMascotInline(pose, t)

	a.spinner.Style = lipgloss.NewStyle().Foreground(t.Accent)
	var label string
	if a.summarizing {
		label = lipgloss.JoinHorizontal(lipgloss.Bottom,
			lipgloss.NewStyle().Foreground(t.Accent).Render("🔍"),
			lipgloss.NewStyle().Foreground(t.Subtle).Render(" Summarizing results"),
			lipgloss.NewStyle().Foreground(t.Subtle).Render(" · "),
			a.spinner.View(),
		)
	} else {
		label = lipgloss.JoinHorizontal(lipgloss.Bottom,
			lipgloss.NewStyle().Foreground(t.MascotColor).Render("🦙"),
			lipgloss.NewStyle().Foreground(t.Subtle).Render(" "+pose.Caption),
			lipgloss.NewStyle().Foreground(t.Subtle).Render(" · "),
			a.spinner.View(),
		)
	}

	bw := a.bubbleWidth()
	bubble := a.chatBubbleStyle("assistant", t, bw)

	textW := bw - 4 - lipgloss.Width(mascotRender) - 2
	if textW < 20 {
		textW = 20
	}

	var content string
	if a.streamingRaw.Len() == 0 {
		phrase := thinkingPhrases[(a.mascotFrame/40)%len(thinkingPhrases)]
		shimmer := shimmerText(t, truncateText(phrase, textW), a.mascotFrame) +
			lipgloss.NewStyle().Foreground(t.Subtle).Render("…")
		shimmerBlock := lipgloss.PlaceVertical(lipgloss.Height(mascotRender), lipgloss.Center, shimmer)
		content = lipgloss.JoinHorizontal(lipgloss.Top, mascotRender, "  ", shimmerBlock)
	} else {
		cursorStyle := lipgloss.NewStyle().Foreground(t.Accent)
		if (a.mascotFrame/6)%2 == 0 {
			cursorStyle = lipgloss.NewStyle().Foreground(t.Primary)
		}
		text := lipgloss.NewStyle().
			Foreground(t.Foreground).
			Width(textW).
			Render(a.streamingRaw.String() + cursorStyle.Render("▍"))
		content = lipgloss.JoinHorizontal(lipgloss.Top, mascotRender, "  ", text)
	}

	if a.thinkingRaw.Len() > 0 {
		thinking := lipgloss.NewStyle().
			Foreground(t.Subtle).
			Italic(true).
			Width(textW).
			Render("💭 " + thinkingTail(a.thinkingRaw.String(), textW*3))
		content = lipgloss.JoinVertical(lipgloss.Left, thinking, "", content)
	}

	return a.centerTranscript(lipgloss.JoinVertical(lipgloss.Left, label, bubble.Render(content))) + "\n"
}

// thinkingTail returns the last max runes of a thinking string, prefixed with
// an ellipsis when it has been trimmed, so live reasoning stays bounded.
func thinkingTail(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return "…" + string(r[len(r)-max+1:])
}

func (a *App) renderSearchingMessage() string {
	t := CurrentTheme
	pose := mascot.DancingPose(a.mascotFrame / 3)
	mascotRender := renderMascotInline(pose, t)

	a.spinner.Style = lipgloss.NewStyle().Foreground(t.Accent)
	label := lipgloss.JoinHorizontal(lipgloss.Bottom,
		lipgloss.NewStyle().Foreground(t.Accent).Render("🔍"),
		lipgloss.NewStyle().Foreground(t.Subtle).Render(" web search"),
		lipgloss.NewStyle().Foreground(t.Subtle).Render(" · "),
		a.spinner.View(),
	)

	bw := a.bubbleWidth()
	bubble := a.chatBubbleStyle("assistant", t, bw)

	shimmer := shimmerText(t, "Searching the web", a.mascotFrame) +
		lipgloss.NewStyle().Foreground(t.Subtle).Render("…")
	queryNote := fmt.Sprintf(" · up to %d", a.searchResultCount())
	if a.searchSummarize {
		queryNote += " · summarize"
	}
	query := lipgloss.NewStyle().Foreground(t.Subtle).
		Render(truncateText(a.searchQuery, bw-24) + queryNote)

	block := lipgloss.JoinVertical(lipgloss.Left, shimmer, query)
	block = lipgloss.PlaceVertical(lipgloss.Height(mascotRender), lipgloss.Center, block)
	content := lipgloss.JoinHorizontal(lipgloss.Top, mascotRender, "  ", block)

	return a.centerTranscript(lipgloss.JoinVertical(lipgloss.Left, label, bubble.Render(content))) + "\n"
}

func (a *App) renderSearchResults(msg ChatMessage, t Theme, w int) string {
	if w < 20 {
		w = 20
	}

	if len(msg.Results) == 0 {
		return lipgloss.NewStyle().Foreground(t.Subtle).Render("No results found.")
	}

	var sb strings.Builder
	for i, r := range msg.Results {
		if i > 0 {
			sb.WriteString("\n")
		}
		num := lipgloss.NewStyle().Foreground(t.Subtle).Render(fmt.Sprintf("%d. ", i+1))
		title := lipgloss.NewStyle().Foreground(t.Primary).Bold(true).
			Render(truncateText(r.Title, w-3))
		url := lipgloss.NewStyle().Foreground(t.Accent).
			Render(truncateText(r.URL, w-3))
		snippet := lipgloss.NewStyle().Foreground(t.Subtle).
			Width(w - 3).
			MaxHeight(3).
			Render(strings.TrimSpace(r.Content))
		sb.WriteString(num + title + "\n" + url + "\n" + snippet + "\n")
	}
	return sb.String()
}
