package ui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// In-transcript search (ctrl+f): a case-insensitive substring search over
// the rendered chat. The overlay lists every matching line with the term
// highlighted; moving the selection scrolls the viewport to the match and
// inverts the matched term in place. enter jumps and closes, esc restores
// the pre-search scroll position.

// transcriptSearchMaxMatches caps the match list so huge transcripts stay
// snappy while typing.
const transcriptSearchMaxMatches = 200

// transcriptMatch is one occurrence of the query: a line index into the
// rendered content plus the byte range of the match within the line's
// ANSI-stripped text (byte offsets line up 1:1 with the styled line's
// visible bytes, which is what reverseVisibleRange walks).
type transcriptMatch struct {
	line  int
	start int // first byte of the match in the stripped line
	end   int // one past the last byte
}

// openTranscriptSearch shows the search overlay. Blocked while anything
// streams or searches: the transcript is a moving target then.
func (a *App) openTranscriptSearch() {
	if a.streaming || a.searching || a.summarizing || a.compacting {
		return
	}
	a.transcriptSearch = true
	a.transcriptQuery = ""
	a.transcriptMatches = nil
	a.transcriptCursor = 0
	a.transcriptPrevY = a.chatView.YOffset
	a.refreshChatView()
}

// closeTranscriptSearch dismisses the overlay. restore scrolls back to
// the pre-search position and clears the in-place highlight; otherwise
// the jumped position stays and the term stays highlighted in the
// viewport until the next content refresh (typing, sending…), so the
// match is easy to spot in context.
func (a *App) closeTranscriptSearch(restore bool) {
	a.transcriptSearch = false
	if restore {
		a.chatView.SetContent(a.chatContent)
		a.chatView.SetYOffset(a.transcriptPrevY)
	}
}

// refreshTranscriptMatches recomputes the match list from the current
// content. Matching is a case-insensitive substring search (byte offsets
// are kept only when the lowercased line has the same byte length — the
// rare rune that changes length under ToLower falls back to a
// case-sensitive search for that line).
func (a *App) refreshTranscriptMatches() {
	a.transcriptMatches = nil
	a.transcriptCursor = 0
	if !a.transcriptSearch || a.transcriptQuery == "" {
		return
	}
	q := strings.ToLower(a.transcriptQuery)
	for i, line := range strings.Split(a.chatContent, "\n") {
		plain := stripANSI(line)
		hay := plain
		if lower := strings.ToLower(plain); len(lower) == len(plain) {
			hay = lower
		}
		from := 0
		for from < len(hay) {
			idx := strings.Index(hay[from:], q)
			if idx < 0 {
				break
			}
			a.transcriptMatches = append(a.transcriptMatches, transcriptMatch{
				line:  i,
				start: from + idx,
				end:   from + idx + len(q),
			})
			from += idx + len(q)
			if len(a.transcriptMatches) >= transcriptSearchMaxMatches {
				return
			}
		}
	}
}

// applyTranscriptSelection rewrites the viewport content with the current
// match highlighted and scrolls so the match sits near the middle.
func (a *App) applyTranscriptSelection() {
	if !a.transcriptSearch {
		return
	}
	if len(a.transcriptMatches) == 0 {
		a.chatView.SetContent(a.chatContent)
		return
	}
	if a.transcriptCursor < 0 {
		a.transcriptCursor = 0
	}
	if a.transcriptCursor >= len(a.transcriptMatches) {
		a.transcriptCursor = len(a.transcriptMatches) - 1
	}
	m := a.transcriptMatches[a.transcriptCursor]
	lines := strings.Split(a.chatContent, "\n")
	if m.line < len(lines) {
		lines[m.line] = reverseVisibleRange(lines[m.line], m.start, m.end)
	}
	a.chatView.SetContent(strings.Join(lines, "\n"))

	target := m.line - a.chatView.Height/2
	if target < 0 {
		target = 0
	}
	a.chatView.SetYOffset(target)
}

// moveTranscriptCursor steps the selection (wrap-around) and live-jumps.
func (a *App) moveTranscriptCursor(delta int) {
	if len(a.transcriptMatches) == 0 {
		return
	}
	a.transcriptCursor = (a.transcriptCursor + delta) % len(a.transcriptMatches)
	if a.transcriptCursor < 0 {
		a.transcriptCursor += len(a.transcriptMatches)
	}
	a.applyTranscriptSelection()
}

// handleTranscriptSearchKeys owns the keyboard while the overlay is open:
// typing filters, ↑↓/ctrl+n/ctrl+p move the selection, enter jumps and
// closes, esc closes and restores the previous scroll position.
func (a *App) handleTranscriptSearchKeys(msg tea.KeyMsg) (tea.Cmd, bool) {
	switch msg.String() {
	case "esc", "ctrl+f":
		a.closeTranscriptSearch(true)
		return nil, true
	case "enter":
		// commit: keep the jumped position and the in-place highlight so
		// the match is easy to spot in context
		a.closeTranscriptSearch(false)
		return nil, true
	case "up", "ctrl+p":
		a.moveTranscriptCursor(-1)
		return nil, true
	case "down", "ctrl+n":
		a.moveTranscriptCursor(1)
		return nil, true
	case "backspace":
		if r := []rune(a.transcriptQuery); len(r) > 0 {
			a.transcriptQuery = string(r[:len(r)-1])
			a.refreshTranscriptMatches()
			a.applyTranscriptSelection()
		}
		return nil, true
	default:
		if s, ok := isPrintableSearchKey(msg); ok {
			a.transcriptQuery += s
			a.refreshTranscriptMatches()
			a.applyTranscriptSelection()
		}
		return nil, true
	}
}

// renderTranscriptSearch draws the search overlay over the live chat: a
// query box, the match list with the term inverted, and hints.
func (a *App) renderTranscriptSearch(t Theme) string {
	w, _ := a.modalSize()

	cursor := "▏"
	if (a.mascotFrame/6)%2 == 1 {
		cursor = " "
	}
	queryBox := lipgloss.NewStyle().
		Foreground(t.Foreground).
		Background(t.Surface).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(t.Primary).
		Padding(0, 1).
		Width(w - 2).
		Render("❯ " + a.transcriptQuery + lipgloss.NewStyle().Foreground(t.Accent).Render(cursor))

	var rows strings.Builder
	switch {
	case a.transcriptQuery == "":
		rows.WriteString(lipgloss.NewStyle().Foreground(t.Subtle).
			Render("type to search the conversation (titles, text, tool output…)"))
		rows.WriteString("\n")
	case len(a.transcriptMatches) == 0:
		rows.WriteString(lipgloss.NewStyle().Foreground(t.Subtle).
			Render("no matches for " + a.transcriptQuery))
		rows.WriteString("\n")
	default:
		const window = 8
		top := a.transcriptCursor - window/2
		if top+window > len(a.transcriptMatches) {
			top = len(a.transcriptMatches) - window
		}
		if top < 0 {
			top = 0
		}
		for i := top; i < len(a.transcriptMatches) && i < top+window; i++ {
			m := a.transcriptMatches[i]
			rows.WriteString(a.renderTranscriptMatchRow(t, m, i == a.transcriptCursor, w))
			rows.WriteString("\n")
		}
	}

	status := ""
	if len(a.transcriptMatches) > 0 {
		status = lipgloss.NewStyle().Foreground(t.Subtle).
			Render(" " + itoa(len(a.transcriptMatches)) + " matches")
	}
	head := lipgloss.JoinHorizontal(lipgloss.Bottom, queryBox, status)

	footer := lipgloss.NewStyle().Foreground(t.Subtle).
		Render("type to search · ↑↓ next/prev · enter jump · esc back")
	body := lipgloss.JoinVertical(lipgloss.Left, head, "", rows.String(), footer)

	return a.renderModal(t, "Search chat", body)
}

// renderTranscriptMatchRow draws one match: the line number and a windowed
// snippet with the term inverted (the snippet is plain text the overlay
// renders itself, so column math stays exact).
func (a *App) renderTranscriptMatchRow(t Theme, m transcriptMatch, selected bool, w int) string {
	lines := strings.Split(a.chatContent, "\n")
	plain := ""
	if m.line < len(lines) {
		plain = stripANSI(lines[m.line])
	}
	snippet := matchSnippet(plain, m.start, m.end, 44)

	label := lipgloss.NewStyle().Foreground(t.Subtle).Render(padLeft(itoa(m.line+1), 5) + " ")
	row := lipgloss.JoinHorizontal(lipgloss.Bottom, label,
		lipgloss.NewStyle().Foreground(t.Foreground).Render(snippet))

	if selected {
		marker := lipgloss.NewStyle().Foreground(t.Accent).Render("❯ ")
		row = lipgloss.JoinHorizontal(lipgloss.Bottom, marker, row)
		return lipgloss.NewStyle().
			Background(t.SurfaceActive).
			Padding(0, 1).
			Width(w - 2).
			Render(row)
	}
	return lipgloss.NewStyle().Padding(0, 1).Width(w - 2).
		Render(lipgloss.JoinHorizontal(lipgloss.Bottom, "  ", row))
}

// matchSnippet cuts a window around the match and inverts the matched term.
// start/end are byte offsets into plain (matching is ASCII-stable, see
// refreshTranscriptMatches).
func matchSnippet(plain string, start, end int, width int) string {
	const pad = 16
	if end > len(plain) {
		end = len(plain)
	}
	lo := start - pad
	if lo < 0 {
		lo = 0
	}
	hi := end + pad
	if hi > len(plain) {
		hi = len(plain)
	}
	// widen the window when the match itself overflows width
	if hi-lo < width {
		lo2 := lo - (width-(hi-lo))/2
		if lo2 < 0 {
			lo2 = 0
		}
		lo = lo2
		if hi < lo+width {
			hi = lo + width
		}
		if hi > len(plain) {
			hi = len(plain)
		}
	}

	snip := plain[lo:hi]
	prefix, suffix := "", ""
	if lo > 0 {
		prefix = "…"
	}
	if hi < len(plain) {
		suffix = "…"
	}
	s := start - lo
	e := end - lo
	if s < 0 {
		s = 0
	}
	if e > len(snip) {
		e = len(snip)
	}
	// truncate the window to the row width from the left (the match stays
	// visible; extremely long matches clip)
	if len(snip) > width {
		snip = snip[:width]
		if e > width {
			e = width
		}
	}
	return prefix + snip[:s] + "\x1b[7m" + snip[s:e] + "\x1b[27m" + snip[e:] + suffix
}

// reverseVisibleRange wraps the visible bytes in [start, end) of a styled
// line with reverse-video SGR markers. ANSI escape sequences are copied
// through without counting toward the offset; an SGR reset inside the
// range re-emits the reverse mode so the rest of the match stays
// highlighted.
func reverseVisibleRange(styled string, start, end int) string {
	if start >= end || start < 0 {
		return styled
	}
	var sb strings.Builder
	visible := 0
	inMatch := false
	i := 0
	for i < len(styled) {
		if styled[i] == 0x1b {
			j := ansiSeqEnd(styled, i)
			sb.WriteString(styled[i:j])
			// a style reset inside the match would cancel the reverse
			// attribute — turn it back on for the rest of the match
			if inMatch && j-i >= 3 && styled[j-1] == 'm' {
				sb.WriteString("\x1b[7m")
			}
			i = j
			continue
		}
		if !inMatch && visible >= start && visible < end {
			sb.WriteString("\x1b[7m")
			inMatch = true
		}
		if inMatch && visible >= end {
			sb.WriteString("\x1b[27m")
			inMatch = false
		}
		sb.WriteByte(styled[i])
		visible++
		i++
	}
	if inMatch {
		sb.WriteString("\x1b[27m")
	}
	return sb.String()
}

// ansiSeqEnd returns the index just past the escape sequence starting at
// i (CSI sequences only — lipgloss emits no OSC).
func ansiSeqEnd(s string, i int) int {
	if i+1 < len(s) && s[i+1] == '[' {
		j := i + 2
		for j < len(s) {
			c := s[j]
			j++
			if c >= 0x40 && c <= 0x7e {
				break
			}
		}
		return j
	}
	return i + 2
}

// itoa is a tiny local helper (strconv-free) for row labels.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}

// padLeft right-aligns s in a field of n spaces.
func padLeft(s string, n int) string {
	for len([]rune(s)) < n {
		s = " " + s
	}
	return s
}
