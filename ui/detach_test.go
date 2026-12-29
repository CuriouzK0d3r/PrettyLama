package ui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"

	tea "github.com/charmbracelet/bubbletea"
)

func detachApp(t *testing.T) *App {
	t.Helper()
	a := searchChatApp(t)
	a.pending = []ollama.Attachment{
		{Name: "notes.md", Kind: "text", Text: "notes"},
		{Name: "report.pdf", Kind: "text", Text: "report"},
		{Name: "cat.png", Kind: "image", Size: 1024},
	}
	return a
}

func runDetach(a *App, line string) {
	a.input.SetValue(line)
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})
}

func lastSystemMessage(a *App) string {
	for i := len(a.messages) - 1; i >= 0; i-- {
		if a.messages[i].Role == "system" {
			return a.messages[i].Content
		}
	}
	return ""
}

func pendingNames(a *App) []string {
	out := make([]string, len(a.pending))
	for i, att := range a.pending {
		out[i] = att.Name
	}
	return out
}

func TestDetachByIndex(t *testing.T) {
	a := detachApp(t)

	runDetach(a, "/detach 2")

	if names := pendingNames(a); len(names) != 2 || names[0] != "notes.md" || names[1] != "cat.png" {
		t.Fatalf("pending after /detach 2 = %v, want notes.md + cat.png", names)
	}
	if msg := lastSystemMessage(a); !strings.Contains(msg, "report.pdf") {
		t.Errorf("confirmation should name the detached file: %q", msg)
	}
	if a.input.Value() != "" {
		t.Error("input should be cleared after /detach")
	}
}

func TestDetachByIndexBadNumber(t *testing.T) {
	a := detachApp(t)

	runDetach(a, "/detach 0")
	runDetach(a, "/detach 99")
	if len(a.pending) != 3 {
		t.Fatalf("out-of-range indexes must remove nothing, pending = %+v", a.pending)
	}
	if msg := lastSystemMessage(a); !strings.Contains(msg, "#99") {
		t.Errorf("expected out-of-range notice: %q", msg)
	}
}

func TestDetachByNameExactAndPartial(t *testing.T) {
	a := detachApp(t)

	runDetach(a, "/detach cat.png")
	if names := pendingNames(a); len(names) != 2 || names[1] != "report.pdf" {
		t.Fatalf("exact name detach failed: %+v", names)
	}

	// partial name resolves via fuzzy matching (r-p-r-t only in report.pdf)
	runDetach(a, "/detach rpt")
	if names := pendingNames(a); len(names) != 1 || names[0] != "notes.md" {
		t.Fatalf("fuzzy name detach failed: %+v", names)
	}

	// case-insensitive
	a.pending = []ollama.Attachment{{Name: "Big-Notes.MD", Kind: "text", Text: "x"}}
	runDetach(a, "/detach big-notes")
	if len(a.pending) != 0 {
		t.Fatalf("case-insensitive detach failed: %+v", a.pending)
	}
}

func TestDetachAmbiguousName(t *testing.T) {
	a := detachApp(t)
	a.pending = []ollama.Attachment{
		{Name: "alpha.md", Kind: "text", Text: "a"},
		{Name: "alpha.txt", Kind: "text", Text: "b"},
	}

	runDetach(a, "/detach alpha")

	if len(a.pending) != 2 {
		t.Fatalf("ambiguous match must remove nothing, pending = %+v", a.pending)
	}
	msg := lastSystemMessage(a)
	if !strings.Contains(msg, "alpha.md") || !strings.Contains(msg, "alpha.txt") || !strings.Contains(msg, "match") {
		t.Errorf("expected ambiguity notice naming both files: %q", msg)
	}
}

func TestDetachNoMatch(t *testing.T) {
	a := detachApp(t)

	runDetach(a, "/detach zzz.zip")
	if len(a.pending) != 3 {
		t.Fatalf("no-match must remove nothing, pending = %+v", a.pending)
	}
	if msg := lastSystemMessage(a); !strings.Contains(msg, "zzz.zip") {
		t.Errorf("expected no-match notice: %q", msg)
	}
}

func TestDetachAll(t *testing.T) {
	a := detachApp(t)

	runDetach(a, "/detach all")

	if len(a.pending) != 0 {
		t.Fatalf("all should clear the tray, pending = %+v", a.pending)
	}
	if msg := lastSystemMessage(a); !strings.Contains(msg, "3 attachments") {
		t.Errorf("confirmation should count detached files: %q", msg)
	}
}

func TestDetachListsWhenBare(t *testing.T) {
	a := detachApp(t)

	runDetach(a, "/detach")

	if len(a.pending) != 3 {
		t.Fatalf("bare /detach removes nothing, pending = %+v", a.pending)
	}
	msg := lastSystemMessage(a)
	for _, want := range []string{"3 files attached", "1📎 notes.md", "2📕 report.pdf", "3🖼 cat.png"} {
		if !strings.Contains(msg, want) {
			t.Errorf("list missing %q:\n%s", want, msg)
		}
	}
}

func TestDetachNothingPending(t *testing.T) {
	a := searchChatApp(t)

	runDetach(a, "/detach")
	runDetach(a, "/detach all")
	runDetach(a, "/detach 1")

	if len(a.messages) != 3 {
		t.Fatalf("expected three notices, got %+v", a.messages)
	}
	for _, m := range a.messages {
		if !strings.Contains(m.Content, "Nothing is attached") {
			t.Errorf("empty-tray detach should explain itself: %q", m.Content)
		}
	}
}

func TestDetachKeepsOthersIntactForSend(t *testing.T) {
	var chatReq map[string]any
	chatTestServer(t, []string{"ok"}, &chatReq)

	a := detachApp(t)
	runDetach(a, "/detach report.pdf")
	runDetach(a, "/detach cat.png")
	if len(a.pending) != 1 {
		t.Fatalf("only notes.md should remain, pending = %+v", a.pending)
	}

	a.input.SetValue("use the notes")
	_, cmd := a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	_ = cmd()

	var reqBody struct {
		Messages []ollama.Message `json:"messages"`
	}
	raw, _ := json.Marshal(chatReq)
	json.Unmarshal(raw, &reqBody)
	last := reqBody.Messages[len(reqBody.Messages)-1]
	// attachments travel as text inside the prompt content
	if !strings.Contains(last.Content, `Attached file "notes.md"`) {
		t.Errorf("surviving attachment missing from request: %q", last.Content)
	}
	if strings.Contains(last.Content, "report.pdf") || strings.Contains(last.Content, "Attached image") {
		t.Errorf("detached file must not leak into the request: %q", last.Content)
	}
}

func TestTrayChipsAreNumbered(t *testing.T) {
	a := detachApp(t)
	a.width = 150 // room for every chip beside the hint

	tray := stripANSI(a.renderPendingTray(CurrentTheme))
	for _, want := range []string{"1📎 notes.md", "2📕 report.pdf", "3🖼 cat.png", "/detach <n|name|all>"} {
		if !strings.Contains(tray, want) {
			t.Errorf("tray missing %q:\n%s", want, tray)
		}
	}
}

func TestDetachInCommandListAndHelp(t *testing.T) {
	found := false
	for _, c := range slashCommands {
		if c == "/detach" {
			found = true
		}
	}
	if !found {
		t.Error("/detach missing from slashCommands")
	}

	a := newTestApp(t)
	a.state = stateChatting
	a.showHelp = true
	view := stripANSI(a.View())
	if !strings.Contains(view, "/detach") {
		t.Error("help panel missing /detach")
	}
}

func TestDetachTabCompletion(t *testing.T) {
	a := searchChatApp(t)

	a.input.SetValue("/det")
	a.Update(tea.KeyMsg{Type: tea.KeyTab})

	if a.input.Value() != "/detach " {
		t.Errorf("tab completion = %q, want %q", a.input.Value(), "/detach ")
	}
}

func TestFindPendingAttachmentResolution(t *testing.T) {
	pending := []ollama.Attachment{
		{Name: "alpha.md"},
		{Name: "alpha.txt"},
		{Name: "beta-report.pdf"},
	}

	// exact beats everything, even when ambiguous by prefix
	if idx, _, amb := findPendingAttachment(pending, "alpha.txt"); idx != 1 || amb {
		t.Errorf("exact match should win: idx=%d amb=%v", idx, amb)
	}

	// two prefix matches are ambiguous, sorted for stable output
	idx, cands, amb := findPendingAttachment(pending, "alpha")
	if idx != -1 || !amb || len(cands) != 2 || cands[0] != "alpha.md" || cands[1] != "alpha.txt" {
		t.Fatalf("prefix ambiguity mishandled: idx=%d cands=%v amb=%v", idx, cands, amb)
	}

	// unique fuzzy subsequence resolves to the best hit
	if idx, _, amb := findPendingAttachment(pending, "betaprt"); idx != 2 || amb {
		t.Errorf("fuzzy resolution failed: idx=%d amb=%v", idx, amb)
	}

	// no match at all
	if idx, cands, amb := findPendingAttachment(pending, "qqq"); idx != -1 || amb || cands != nil {
		t.Errorf("missing name should be a clean miss: idx=%d cands=%v amb=%v", idx, cands, amb)
	}
}

func pressDigitKey(a *App, digit string) {
	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(digit)})
}

func TestPickerDetachKeyMapping(t *testing.T) {
	for i := 1; i <= 9; i++ {
		key := string(rune('0' + i))
		if got := pickerDetachKey(key); got != i {
			t.Errorf("pickerDetachKey(%q) = %d, want %d", key, got, i)
		}
	}
	if got := pickerDetachKey("0"); got != -1 {
		t.Errorf(`pickerDetachKey("0") = %d, want -1 (detach all)`, got)
	}
	for _, key := range []string{"g", "j", "/", "12", "", "a", "enter", "ctrl+x"} {
		if got := pickerDetachKey(key); got != 0 {
			t.Errorf("pickerDetachKey(%q) = %d, want 0", key, got)
		}
	}
}

func TestFilePickerDetachByDigitKeys(t *testing.T) {
	a := detachApp(t)
	a.state = stateFilePicker

	// chip 2 (report.pdf) detaches without leaving the picker
	pressDigitKey(a, "2")
	if names := pendingNames(a); len(names) != 2 || names[1] != "cat.png" {
		t.Fatalf("digit detach failed: %+v", names)
	}
	if a.state != stateFilePicker {
		t.Fatalf("picker should stay open, state = %v", a.state)
	}

	// indices shift after removal: chip 1 is now cat.png
	pressDigitKey(a, "1")
	if names := pendingNames(a); len(names) != 1 || names[0] != "cat.png" {
		t.Fatalf("shifted detach failed: %+v", names)
	}

	// 0 clears the rest
	pressDigitKey(a, "0")
	if len(a.pending) != 0 {
		t.Fatalf("0 should clear the tray, pending = %+v", a.pending)
	}
	if a.state != stateFilePicker {
		t.Fatalf("picker should stay open after clear, state = %v", a.state)
	}
}

func TestFilePickerDigitWithEmptyTray(t *testing.T) {
	a, _ := pickerWithTree(t)

	pressDigitKey(a, "5")
	pressDigitKey(a, "0")

	if len(a.messages) != 0 {
		t.Errorf("digits with an empty tray should be silently ignored, got %+v", a.messages)
	}
}

func TestFilePickerDigitOutOfRange(t *testing.T) {
	a := detachApp(t)
	a.state = stateFilePicker

	pressDigitKey(a, "9")

	if len(a.pending) != 3 {
		t.Fatalf("out-of-range digit must remove nothing, pending = %+v", a.pending)
	}
	if msg := lastSystemMessage(a); !strings.Contains(msg, "#9") {
		t.Errorf("expected out-of-range notice: %q", msg)
	}
}

func TestFilePickerDigitsFeedSearchQuery(t *testing.T) {
	a, _ := pickerWithTree(t)
	a.pending = []ollama.Attachment{{Name: "x.txt", Kind: "text", Text: "x"}}

	// enter fuzzy search, then digits are query text, not detach keys
	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})

	if a.fpQuery != "2" {
		t.Fatalf("query = %q, want %q", a.fpQuery, "2")
	}
	if len(a.pending) != 1 {
		t.Fatalf("search-mode digits must not detach, pending = %+v", a.pending)
	}
}

func TestFilePickerTrayShowsDetachHints(t *testing.T) {
	a := detachApp(t)
	a.state = stateFilePicker

	view := stripANSI(a.View())
	for _, want := range []string{"1📎 notes.md", "2📕 report.pdf", "3🖼 cat.png", "1-9 detach · 0 clear"} {
		if !strings.Contains(view, want) {
			t.Errorf("picker view missing %q:\n%s", want, view)
		}
	}

	// while fuzzy search is active the detach hint hides (keys are dead)
	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	view = stripANSI(a.View())
	if strings.Contains(view, "1-9 detach") {
		t.Errorf("detach hint must hide during search:\n%s", view)
	}

	// and returns once search is left
	a.Update(tea.KeyMsg{Type: tea.KeyEsc})
	view = stripANSI(a.View())
	if !strings.Contains(view, "1-9 detach") {
		t.Errorf("detach hint should return after leaving search:\n%s", view)
	}
}
