package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// The textarea draws its prompt on every row, so an idle 3-row composer
// rendered three bare "▸" lines. At rest the composer must be a single row.
func TestComposerSingleRowAtRest(t *testing.T) {
	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting

	if a.composerH != 1 {
		t.Fatalf("composerH = %d at rest, want 1", a.composerH)
	}
	area := stripANSI(a.renderInputArea(CurrentTheme))
	if n := strings.Count(area, "▸"); n != 1 {
		t.Errorf("composer shows %d prompt rows at rest, want 1:\n%s", n, area)
	}
}

// A resize must not re-inflate the idle composer.
func TestComposerStaysSingleRowAfterResize(t *testing.T) {
	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting

	a.Update(tea.WindowSizeMsg{Width: 90, Height: 40})
	a.Update(tea.WindowSizeMsg{Width: 140, Height: 50})

	area := stripANSI(a.renderInputArea(CurrentTheme))
	if n := strings.Count(area, "▸"); n != 1 {
		t.Errorf("composer shows %d prompt rows after resize, want 1:\n%s", n, area)
	}
}

// The composer grows with the draft (logical lines) and shrinks back when
// the draft clears.
func TestComposerGrowsAndShrinksWithDraft(t *testing.T) {
	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting

	a.input.SetValue("one\ntwo")
	a.renderInputArea(CurrentTheme)
	if a.composerH != 2 {
		t.Fatalf("composerH = %d for a 2-line draft, want 2", a.composerH)
	}

	a.input.SetValue("")
	a.renderInputArea(CurrentTheme)
	if a.composerH != 1 {
		t.Fatalf("composerH = %d after clearing the draft, want 1", a.composerH)
	}
}

// A long single-line draft soft-wraps inside the editor; the composer must
// grow to show the wrapped rows (capped at 6).
func TestComposerGrowsWithWrappedDraft(t *testing.T) {
	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting

	a.input.SetValue(strings.Repeat("word ", 60))
	a.renderInputArea(CurrentTheme)
	if a.composerH <= 2 {
		t.Fatalf("composerH = %d for a wrapped draft, want > 2", a.composerH)
	}
	if a.composerH > 6 {
		t.Fatalf("composerH = %d, want capped at 6", a.composerH)
	}
}

// After the composer grows, its viewport must re-anchor to the top of the
// draft: the editor only scrolls the cursor into view (never back up), so
// the window used to stay where the shorter composer scrolled it — hiding
// the first wrapped rows behind bare end-of-buffer prompt rows.
func TestComposerGrownWindowShowsWholeDraft(t *testing.T) {
	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting

	// One long paragraph that wraps over several display rows, with a
	// distinctive head so the window's first row is recognizable.
	draft := "HEADLINE " + strings.Repeat("word ", 30)

	// Simulate the insert landing while the composer is still one row tall
	// (a batched paste) so the editor scrolls its viewport down to the
	// cursor before the height catches up at render time.
	a.input.SetHeight(1)
	a.composerH = 1
	a.renderInputArea(CurrentTheme) // establish the viewport's prior content
	a.input.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(draft)})

	a.renderInputArea(CurrentTheme)
	if a.composerH <= 1 {
		t.Fatalf("composerH = %d, want grown", a.composerH)
	}

	// The first prompt row must carry the draft's head, proving the window
	// starts at the top of the draft instead of staying scrolled.
	area := stripANSI(a.renderInputArea(CurrentTheme))
	first := ""
	for _, ln := range strings.Split(area, "\n") {
		if trimmed := strings.TrimLeft(ln, " "); strings.HasPrefix(trimmed, "▸") {
			first = trimmed
			break
		}
	}
	if !strings.Contains(first, "HEADLINE") {
		t.Errorf("composer window does not start at the top of the draft:\n%s", area)
	}
}
