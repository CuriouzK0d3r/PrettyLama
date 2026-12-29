package ui

import tea "github.com/charmbracelet/bubbletea"

// editLastMessage pops the last user turn for retyping: trailing assistant,
// tool, search and system notes after that user message are dropped, its
// text loads into the composer, and its attachments return to the tray. No
// history branching — the turn is gone; sending creates a fresh one.
func (a *App) editLastMessage() tea.Cmd {
	if a.streaming || a.searching || a.summarizing {
		return nil
	}

	lastUser := -1
	for i := len(a.messages) - 1; i >= 0; i-- {
		if a.messages[i].Role == "user" {
			lastUser = i
			break
		}
	}
	if lastUser < 0 {
		a.addSystemMessage("Nothing to edit — no message of yours in this chat.")
		return nil
	}

	msg := a.messages[lastUser]
	a.messages = a.messages[:lastUser]
	a.pending = msg.Attachments
	a.input.SetValue(msg.Content)
	a.input.CursorEnd()
	a.showWelcome = len(a.messages) == 0 && len(a.pending) == 0
	a.refreshChatView()

	return nil
}
