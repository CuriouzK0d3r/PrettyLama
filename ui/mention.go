package ui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// mentionMaxMatches caps how many rows the @-mention popup shows.
const mentionMaxMatches = 8

// mentionToken finds an active @-mention token ending at cursor position pos
// in the composer value. A token starts at an @ that begins the input or
// follows a space/tab (so mid-word @ like mail@host never triggers) and the
// query up to pos holds no space/tab (typing a space closes the popup); an
// @ sitting directly under the cursor also opens a token with an empty
// query. pos is clamped to the value length first.
func mentionToken(value string, pos int) (start int, query string, ok bool) {
	if pos > len(value) {
		pos = len(value)
	}
	i := strings.LastIndexByte(value[:pos], '@')
	if i < 0 && pos < len(value) && value[pos] == '@' {
		// the cursor sits immediately before an @ (a bare @ with the
		// cursor still at column 0): the token starts there
		i = pos
	}
	if i < 0 {
		return 0, "", false
	}
	if i != 0 {
		if prev := value[i-1]; prev != ' ' && prev != '\t' {
			return 0, "", false
		}
	}
	end := pos
	if end < i+1 {
		end = i + 1
	}
	for _, r := range value[i+1 : end] {
		if r == ' ' || r == '\t' {
			return 0, "", false
		}
	}
	return i, value[i+1 : end], true
}

// cursorPos returns the character offset of the composer cursor in the full
// input value (the textarea does not expose it; Position is a textinput
// method). LineInfo's CharOffset is the cursor's offset within the current
// logical line, so a plain sum of the preceding lines plus it is exact.
func (a *App) cursorPos() int {
	lines := strings.Split(a.input.Value(), "\n")
	row := a.input.Line()
	if row >= len(lines) {
		row = len(lines) - 1
	}
	pos := 0
	for i := 0; i < row; i++ {
		pos += len([]rune(lines[i])) + 1
	}
	pos += a.input.LineInfo().CharOffset
	if pos < 0 {
		pos = 0
	}
	return pos
}

// syncMention refreshes the @-mention popup state after every input
// keystroke. The attachable-file index is shared with the picker search:
// the first token triggers one background walk (walkFilesCmd) and later
// keystrokes only filter the in-memory list.
func (a *App) syncMention() tea.Cmd {
	value := a.input.Value()
	_, query, ok := mentionToken(value, a.cursorPos())
	if !ok || strings.HasPrefix(value, "/") {
		// no live token, or slash-command context — /file @x stays a
		// plain command line
		a.atMatches = nil
		a.atCursor = 0
		a.atQuery = ""
		return nil
	}
	if !a.atIndexed && !a.atWalking {
		a.atWalking = true
		a.atWalkRoot = a.mentionDir
		a.atWalkErr = ""
		return walkFilesCmd(a.mentionDir)
	}
	if a.atWalking {
		a.atMatches = nil
		return nil
	}
	// index ready: a bare @ lists the first indexed files in walk order,
	// a query fuzzy-filters the whole index
	if query == "" {
		n := len(a.atIndex)
		if n > mentionMaxMatches {
			n = mentionMaxMatches
		}
		a.atMatches = a.atIndex[:n]
	} else {
		a.atMatches = filterFileHits(a.atIndex, query, mentionMaxMatches)
	}
	a.atQuery = query
	if len(a.atMatches) == 0 {
		a.atCursor = 0
	} else if a.atCursor >= len(a.atMatches) {
		a.atCursor = len(a.atMatches) - 1
	}
	return nil
}

// mentionQuery returns the live @-token query. It only reports a token when
// the query matches the one the popup state was synced with, so stale state
// from non-keystroke input changes (ctrl+u, /detach, edit-last, new chat)
// stays inert until the next keystroke resyncs.
func (a *App) mentionQuery() (string, bool) {
	value := a.input.Value()
	_, query, ok := mentionToken(value, a.cursorPos())
	if !ok || strings.HasPrefix(value, "/") || query != a.atQuery {
		return "", false
	}
	return query, true
}

// mentionActive reports whether the @-mention popup is showing rows: it
// gates key interception and the hint swap.
func (a *App) mentionActive() bool {
	if len(a.atMatches) == 0 {
		return false
	}
	_, ok := a.mentionQuery()
	return ok
}

// handleMentionKeys intercepts the composer keys the popup owns while it is
// active: ↑↓ move the selection (overriding history recall), enter/tab
// attach the selected file (overriding send/autocomplete), esc dismisses.
// Everything else falls through to the composer.
func (a *App) handleMentionKeys(msg tea.KeyMsg) (tea.Cmd, bool) {
	if !a.mentionActive() {
		return nil, false
	}
	switch msg.String() {
	case "up":
		if a.atCursor > 0 {
			a.atCursor--
		}
		return nil, true
	case "down":
		if a.atCursor < len(a.atMatches)-1 {
			a.atCursor++
		}
		return nil, true
	case "enter", "tab":
		a.selectMention()
		return nil, true
	case "esc":
		// dismiss without clearing atQuery so the popup can't reappear
		// until the next keystroke
		a.atMatches = nil
		a.atCursor = 0
		return nil, true
	}
	return nil, false
}

// selectMention attaches the highlighted match: the @token is stripped from
// the composer (the tray chip is the only trace) and the file joins the
// pending tray with its usual dedupe/readability messages.
func (a *App) selectMention() {
	if a.atCursor < 0 || a.atCursor >= len(a.atMatches) {
		return
	}
	hit := a.atMatches[a.atCursor]
	value := a.input.Value()
	if start, _, ok := mentionToken(value, a.cursorPos()); ok {
		a.input.SetValue(value[:start] + value[a.cursorPos():])
		a.input.SetCursor(start)
	}
	a.atMatches = nil
	a.atCursor = 0
	a.atQuery = ""
	a.attachPending(hit.abs)
}

// renderMentionPopup renders the inline @-mention list above the composer,
// or "" when there is nothing to show.
func (a *App) renderMentionPopup(t Theme) string {
	if _, ok := a.mentionQuery(); !ok {
		return ""
	}
	subtle := lipgloss.NewStyle().Foreground(t.Subtle)
	switch {
	case a.atWalkErr != "":
		return subtle.Render("⚠ scan failed: " + a.atWalkErr)
	case len(a.atMatches) > 0:
		rows := make([]string, len(a.atMatches))
		for i, hit := range a.atMatches {
			if i == a.atCursor {
				rows[i] = lipgloss.NewStyle().Foreground(t.Accent).Render("❯ ") +
					lipgloss.NewStyle().Foreground(t.Primary).Bold(true).Render(hit.rel)
			} else {
				rows[i] = subtle.Render("  ") +
					lipgloss.NewStyle().Foreground(t.Foreground).Render(hit.rel)
			}
		}
		return strings.Join(rows, "\n")
	case a.atWalking:
		return subtle.Render("indexing files…")
	case a.atQuery != "":
		return subtle.Render("no matching files")
	}
	// bare @ with an empty index: nothing to show yet
	return ""
}
