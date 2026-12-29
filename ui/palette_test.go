package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestFuzzyMatch(t *testing.T) {
	cases := []struct {
		query, s string
		want     bool
	}{
		{"", "anything", true},
		{"search", "/search", true},
		{"sch", "/search -s", true},
		{"srh", "/search", true},  // ordered subsequence, not contiguous
		{"hcs", "/search", false}, // wrong order
		{"xyz", "/search", false},
		{"FILE", "/file attach a file", true}, // matches description too
	}
	for _, c := range cases {
		if got := fuzzyMatch(c.query, c.s); got != c.want {
			t.Errorf("fuzzyMatch(%q, %q) = %v, want %v", c.query, c.s, got, c.want)
		}
	}
}

func TestPaletteOpensAndFilters(t *testing.T) {
	a := newTestApp(t)
	a.state = stateChatting

	a.openPalette()
	if !a.paletteOpen {
		t.Fatal("palette did not open")
	}
	if len(a.paletteMatches) == 0 {
		t.Fatal("palette should list items when empty")
	}
	all := len(a.paletteMatches)

	a.paletteQuery = "voice"
	a.filterPalette()
	if len(a.paletteMatches) == 0 || len(a.paletteMatches) >= all {
		t.Fatalf("typing a query should narrow the list: %d of %d", len(a.paletteMatches), all)
	}
	if a.paletteMatches[0].id != "/voice" {
		t.Errorf("expected /voice first, got %s", a.paletteMatches[0].id)
	}
}

func TestPaletteFillDropsComposerText(t *testing.T) {
	a := newTestApp(t)
	a.state = stateChatting
	a.openPalette()

	a.paletteQuery = "search"
	a.filterPalette()
	it := a.paletteMatches[0]

	cmd := a.executePaletteItem(it)
	if cmd != nil {
		t.Errorf("fill items should return no command, got %v", cmd)
	}
	if a.paletteOpen {
		t.Error("palette should close after executing")
	}
	if got := a.input.Value(); got != "/search " {
		t.Errorf("composer should hold %q, got %q", "/search ", got)
	}
}

func TestPaletteRunExecutesAction(t *testing.T) {
	a := newTestApp(t)
	a.state = stateChatting
	a.openPalette()

	var it paletteItem
	for _, p := range a.paletteMatches {
		if p.id == "/help" {
			it = p
			break
		}
	}
	if it.id == "" {
		t.Fatal("/help not in the palette")
	}

	cmd := a.executePaletteItem(it)
	if cmd != nil {
		t.Error("help action should not return a command")
	}
	if !a.showHelp {
		t.Error("executing /help should open the help overlay")
	}
	if a.paletteOpen {
		t.Error("palette should close after executing")
	}
}

func TestPaletteEscCloses(t *testing.T) {
	a := newTestApp(t)
	a.state = stateChatting
	a.openPalette()

	if _, handled := a.handlePaletteKeys(tea.KeyMsg{Type: tea.KeyEsc}); !handled {
		t.Error("esc should be handled by the palette")
	}
	if a.paletteOpen {
		t.Error("esc should close the palette")
	}
}
