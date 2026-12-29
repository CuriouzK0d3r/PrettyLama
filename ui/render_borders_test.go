package ui

import (
	"strings"
	"testing"
	"time"
)

// One-sided lipgloss borders (BorderTop/BorderBottom without a Border style)
// silently render nothing, which erased the status bar hairlines, the
// composer rule and markdown quote bars. These tests pin the visible glyphs.

func TestStatusBarRendersSeparatorRules(t *testing.T) {
	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting

	bar := a.renderStatusBar(CurrentTheme)
	rules := 0
	for _, ln := range strings.Split(bar, "\n") {
		if strings.Count(ln, "─") >= 8 {
			rules++
		}
	}
	// info bar and mode bar each end in a full-width rule
	if rules < 2 {
		t.Errorf("status bar lost its separator rules (%d found):\n%s", rules, bar)
	}
}

func TestComposerRendersTopRule(t *testing.T) {
	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting

	area := a.renderInputArea(CurrentTheme)
	if !strings.Contains(area, "────") {
		t.Errorf("composer top rule missing:\n%s", area)
	}

	// the voice bar replaces the composer while voice mode is on; its rule
	// came from the same broken BorderTop(true) call
	a.voiceMode = true
	area = a.renderInputArea(CurrentTheme)
	if !strings.Contains(area, "────") {
		t.Errorf("voice area top rule missing:\n%s", area)
	}
}

func TestMarkdownQuoteRendersLeftBar(t *testing.T) {
	out := renderMarkdown("> a quoted line", CurrentTheme, 60)
	if !strings.Contains(out, "│") {
		t.Errorf("blockquote lost its left bar:\n%s", out)
	}
}

// The save chip is a multi-line bordered box: every line must start at the
// same column and the visible label must sit inside the recorded hit box.
func TestSaveChipBoxIsAligned(t *testing.T) {
	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.showWelcome = false
	a.messages = []ChatMessage{
		{Role: "user", Content: "q", Time: time.Now()},
		{Role: "assistant", Content: "a", Time: time.Now()},
	}
	content := a.renderChatMessages()

	if len(a.saveButtons) != 1 {
		t.Fatalf("expected 1 save button, got %d", len(a.saveButtons))
	}
	h := a.saveButtons[0]
	lines := strings.Split(content, "\n")
	if h.line < 0 || h.lineEnd >= len(lines) {
		t.Fatalf("hit range %d-%d out of range (%d lines)", h.line, h.lineEnd, len(lines))
	}

	// all three chip lines share the same left edge…
	for ln := h.line; ln <= h.lineEnd; ln++ {
		vis := stripANSI(lines[ln])
		trimmed := strings.TrimLeft(vis, " ")
		if strings.Index(vis, trimmed) != h.colStart {
			t.Errorf("chip line %d starts at col %d, want %d:\n%q", ln,
				strings.Index(vis, trimmed), h.colStart, vis)
		}
	}

	// …the label line is inside the hit box…
	labelCol := strings.Index(stripANSI(lines[h.line+1]), saveButtonLabel)
	if labelCol < h.colStart || labelCol > h.colEnd {
		t.Errorf("label at col %d outside hit box %d-%d", labelCol, h.colStart, h.colEnd)
	}
	// …and the box is actually a box (border corners on every chip line)
	if !strings.Contains(stripANSI(lines[h.line]), "╭") {
		t.Errorf("chip top border missing:\n%q", lines[h.line])
	}
	if !strings.Contains(stripANSI(lines[h.lineEnd]), "╰") {
		t.Errorf("chip bottom border missing:\n%q", lines[h.lineEnd])
	}
}
