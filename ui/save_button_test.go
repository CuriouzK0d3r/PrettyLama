package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func saveButtonTestApp(t *testing.T) *App {
	t.Helper()
	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.showWelcome = false
	a.messages = []ChatMessage{
		{Role: "user", Content: "first question", Time: time.Now()},
		{Role: "assistant", Content: "first answer body", Time: time.Now()},
		{Role: "user", Content: "second question", Time: time.Now()},
		{Role: "assistant", Content: "second answer body", Time: time.Now()},
	}
	a.refreshChatView()
	a.chatView.GotoBottom()
	return a
}

// clickAt translates a saveButtonHit into screen coordinates and returns the
// corresponding left-click mouse message.
func clickAt(a *App, h saveButtonHit) tea.MouseMsg {
	top := lipgloss.Height(a.renderStatusBar(CurrentTheme))
	return tea.MouseMsg{
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonLeft,
		X:      a.chatView.Style.GetPaddingLeft() + h.colStart,
		Y:      top + h.line - a.chatView.YOffset,
	}
}

func TestSaveButtonsRenderPerResponse(t *testing.T) {
	a := saveButtonTestApp(t)

	if len(a.saveButtons) != 2 {
		t.Fatalf("expected one save button per assistant response, got %d", len(a.saveButtons))
	}
	if a.saveButtons[0].msgIdx != 1 || a.saveButtons[1].msgIdx != 3 {
		t.Errorf("buttons mapped to wrong messages: %+v", a.saveButtons)
	}

	out := stripANSI(a.renderChatMessages())
	if n := strings.Count(out, saveButtonLabel); n != 2 {
		t.Errorf("expected 2 visible save chips, got %d", n)
	}

	// The recorded hit box must actually contain the chip (the bordered
	// chip spans several lines: top border, label, bottom border).
	lines := strings.Split(a.renderChatMessages(), "\n")
	for _, h := range a.saveButtons {
		if h.line < 0 || h.lineEnd >= len(lines) || h.line > h.lineEnd {
			t.Fatalf("button line range %d-%d out of range (content has %d lines)", h.line, h.lineEnd, len(lines))
		}
		found := false
		for ln := h.line; ln <= h.lineEnd; ln++ {
			if strings.Contains(stripANSI(lines[ln]), saveButtonLabel) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("chip lines %d-%d do not contain the save chip: %q", h.line, h.lineEnd, lines[h.line])
		}
	}
}

func TestSaveButtonClickExportsResponse(t *testing.T) {
	a := saveButtonTestApp(t)

	model, cmd := a.Update(clickAt(a, a.saveButtons[1]))
	if cmd == nil {
		t.Fatal("click on save chip should trigger a save command")
	}

	msg := cmd()
	saved, ok := msg.(responseSavedMsg)
	if !ok {
		t.Fatalf("expected responseSavedMsg, got %T", msg)
	}
	if saved.err != nil {
		t.Fatalf("save failed: %v", saved.err)
	}
	if !strings.Contains(saved.path, filepath.Join(".prettylama", "saves")) {
		t.Errorf("unexpected save path: %s", saved.path)
	}

	data, err := os.ReadFile(saved.path)
	if err != nil {
		t.Fatalf("read saved file: %v", err)
	}
	if !strings.Contains(string(data), "second answer body") {
		t.Errorf("saved file has wrong content: %q", string(data))
	}

	// Completing the save surfaces a status notice.
	model, _ = model.Update(saved)
	app, ok := model.(*App)
	if !ok {
		t.Fatalf("expected *App, got %T", model)
	}
	if !strings.Contains(app.notice, tildePath(saved.path)) {
		t.Errorf("notice should mention the saved path, got %q", app.notice)
	}
}

func TestSaveButtonClickWhileScrolledStillHits(t *testing.T) {
	a := saveButtonTestApp(t)
	// Pad the transcript so the viewport actually scrolls.
	a.messages[0].Content = strings.Repeat("long first question line\n", 12)
	a.refreshChatView()
	a.chatView.GotoBottom()
	a.chatView.LineUp(2)

	visible := func(h saveButtonHit) bool {
		return h.line >= a.chatView.YOffset && h.lineEnd < a.chatView.YOffset+a.chatView.Height
	}
	var target saveButtonHit
	found := false
	for _, h := range a.saveButtons {
		if visible(h) {
			target = h
			found = true
			break
		}
	}
	if !found {
		t.Fatal("no save button visible after scrolling")
	}

	_, cmd := a.Update(clickAt(a, target))
	if cmd == nil {
		t.Fatal("click after scrolling should still hit the chip")
	}
	if saved, ok := cmd().(responseSavedMsg); ok {
		if saved.err != nil {
			t.Fatalf("save failed: %v", saved.err)
		}
		want := a.messages[target.msgIdx].Content
		data, err := os.ReadFile(saved.path)
		if err != nil {
			t.Fatalf("read saved file: %v", err)
		}
		if !strings.Contains(string(data), want) {
			t.Errorf("scrolled click saved the wrong response: %q", string(data))
		}
	} else {
		t.Fatalf("expected responseSavedMsg, got %T", cmd())
	}
}

func TestSaveButtonClickMissDoesNothing(t *testing.T) {
	a := saveButtonTestApp(t)

	// Click a content line that has no chip (the first user message).
	_, cmd := a.Update(tea.MouseMsg{
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonLeft,
		X:      10,
		Y:      lipgloss.Height(a.renderStatusBar(CurrentTheme)) + 1,
	})
	if cmd != nil {
		t.Error("click outside a chip should not trigger a save")
	}

	// Clicks outside the chat viewport are ignored too.
	_, cmd = a.Update(tea.MouseMsg{
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonLeft,
		X:      10,
		Y:      0,
	})
	if cmd != nil {
		t.Error("click on the status bar should not trigger a save")
	}
}
