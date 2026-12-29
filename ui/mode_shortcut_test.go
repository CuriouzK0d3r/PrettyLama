package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// TestAgentModeShortcut verifies ctrl+a toggles agent mode on and off,
// persists the flag, and reports the change in the transcript.
func TestAgentModeShortcut(t *testing.T) {
	a := newTestApp(t)
	a.state = stateChatting

	a.Update(tea.KeyMsg{Type: tea.KeyCtrlA})
	if !a.agentMode {
		t.Fatal("ctrl+a should enable agent mode")
	}
	last := a.messages[len(a.messages)-1].Content
	if !strings.Contains(last, "Agent mode enabled") {
		t.Errorf("transcript = %q, want an enable notice", last)
	}

	a.Update(tea.KeyMsg{Type: tea.KeyCtrlA})
	if a.agentMode {
		t.Fatal("ctrl+a should disable agent mode")
	}
	last = a.messages[len(a.messages)-1].Content
	if !strings.Contains(last, "Agent mode disabled") {
		t.Errorf("transcript = %q, want a disable notice", last)
	}
}

// TestPlanModeShortcut verifies ctrl+l toggles plan mode both ways and
// reuses /plan's persistence.
func TestPlanModeShortcut(t *testing.T) {
	a := newTestApp(t)
	a.state = stateChatting

	a.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
	if !a.planMode {
		t.Fatal("ctrl+l should enable plan mode")
	}
	last := a.messages[len(a.messages)-1].Content
	if !strings.Contains(last, "Plan mode enabled") {
		t.Errorf("transcript = %q, want an enable notice", last)
	}

	a.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
	if a.planMode {
		t.Fatal("ctrl+l should disable plan mode")
	}
	last = a.messages[len(a.messages)-1].Content
	if !strings.Contains(last, "Plan mode disabled") {
		t.Errorf("transcript = %q, want a disable notice", last)
	}
}

// TestModeShortcutsIgnoredOutsideChatting makes sure a pending approval run
// is never flipped out from under the queue.
func TestModeShortcutsIgnoredOutsideChatting(t *testing.T) {
	a := newTestApp(t)
	a.state = stateToolApproval

	a.Update(tea.KeyMsg{Type: tea.KeyCtrlA})
	if a.agentMode {
		t.Error("ctrl+a must be inert at an approval prompt")
	}
	a.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
	if a.planMode {
		t.Error("ctrl+l must be inert at an approval prompt")
	}
}

// TestModeShortcutsIgnoredWhileSearching keeps the transcript search calm.
func TestModeShortcutsIgnoredWhileSearching(t *testing.T) {
	a := newTestApp(t)
	a.state = stateChatting
	a.searching = true

	a.Update(tea.KeyMsg{Type: tea.KeyCtrlA})
	if a.agentMode {
		t.Error("ctrl+a must be inert during transcript search")
	}
	a.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
	if a.planMode {
		t.Error("ctrl+l must be inert during transcript search")
	}
}

// TestPlanModeChip verifies the status bar shows plan mode when it is on.
func TestPlanModeChip(t *testing.T) {
	a := newTestApp(t)
	a.state = stateChatting
	a.chatModel = "llama3.2"

	if strings.Contains(a.View(), "plan ✓") {
		t.Error("plan chip should be hidden while plan mode is off")
	}
	a.planMode = true
	if !strings.Contains(a.View(), "plan ✓") {
		t.Error("plan chip should appear while plan mode is on")
	}
}
