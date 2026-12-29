package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"
)

func pickerApp(t *testing.T) *App {
	t.Helper()
	a := newTestApp(t)
	a.models = []ollama.Model{
		{Name: "llama3.2:latest", Size: 2019393189},
		{Name: "kimi-k2.7:cloud", Size: 388},
		{Name: "qwen3.5:cloud", Size: 346},
	}
	a.filterModels()
	a.state = stateModelPicker
	return a
}

// Fast typing, bracketed paste and some terminals deliver several characters
// in a single KeyRunes message; the search box must take all of them.
func TestModelPickerSearchAcceptsBatchedRunes(t *testing.T) {
	a := pickerApp(t)

	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("qwen")})
	if a.searchInput != "qwen" {
		t.Fatalf("searchInput = %q, want %q", a.searchInput, "qwen")
	}
	if len(a.filteredIdx) != 1 || a.models[a.filteredIdx[0]].Name != "qwen3.5:cloud" {
		t.Fatalf("batched typing did not filter: %+v", a.filteredIdx)
	}
}

// Pasting a model name (bracketed paste) lands as one multi-rune message too.
func TestModelPickerSearchAcceptsPaste(t *testing.T) {
	a := pickerApp(t)

	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("kimi"), Paste: true})
	if a.searchInput != "kimi" {
		t.Fatalf("searchInput = %q, want %q", a.searchInput, "kimi")
	}
}

// j/k appear in model names (kimi-k2.7, gpt-oss-120b) so they must type into
// the filter, not move the selection.
func TestModelPickerSearchTypesJAndK(t *testing.T) {
	a := pickerApp(t)

	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("kimi-k")})
	if a.searchInput != "kimi-k" {
		t.Fatalf("searchInput = %q, want %q", a.searchInput, "kimi-k")
	}
	if a.cursor != 0 {
		t.Fatalf("j/k moved the cursor: %d", a.cursor)
	}
}

// Arrows still navigate the list while the filter is empty.
func TestModelPickerArrowsStillNavigate(t *testing.T) {
	a := pickerApp(t)

	a.Update(tea.KeyMsg{Type: tea.KeyDown})
	if a.cursor != 1 {
		t.Fatalf("cursor = %d, want 1 after down", a.cursor)
	}
	a.Update(tea.KeyMsg{Type: tea.KeyUp})
	if a.cursor != 0 {
		t.Fatalf("cursor = %d, want 0 after up", a.cursor)
	}
}

// Backspace must remove whole runes, not bytes, or multi-byte input corrupts.
func TestModelPickerBackspaceIsRuneSafe(t *testing.T) {
	a := pickerApp(t)
	a.searchInput = "ünïcödé"
	a.filterModels()

	a.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	if a.searchInput != "ünïcöd" {
		t.Fatalf("searchInput = %q, want %q", a.searchInput, "ünïcöd")
	}
}

func TestModelPickerSpaceTypesIntoFilter(t *testing.T) {
	a := pickerApp(t)

	a.Update(tea.KeyMsg{Type: tea.KeySpace})
	if a.searchInput != " " {
		t.Fatalf("searchInput = %q, want a single space", a.searchInput)
	}
	if len(a.filteredIdx) != 0 {
		t.Fatalf("space filter should match nothing, got %d matches", len(a.filteredIdx))
	}
}

// ctrl+j is the documented shortcut for the picker (ctrl+m can never arrive:
// terminals send Ctrl+M as the Enter byte).
func TestCtrlJOpensModelPicker(t *testing.T) {
	a := newTestApp(t)
	a.state = stateChatting
	a.chatModel = "llama3.2"

	a.Update(tea.KeyMsg{Type: tea.KeyCtrlJ})
	if a.state != stateModelPicker {
		t.Fatalf("ctrl+j should open the picker, state = %v", a.state)
	}
}
