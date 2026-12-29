package ui

import (
	"github.com/CuriouzK0d3r/PrettyLama/ollama"
	"github.com/CuriouzK0d3r/PrettyLama/storage"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Session persistence: new chats, saving, listing/filtering,
// restoring and deleting saved sessions.

func (a *App) newChat() {
	if a.voiceMode {
		a.stopVoiceActivity()
	}
	a.messages = []ChatMessage{}
	a.pending = nil
	a.queue = nil
	a.sessionTitle = ""
	a.showWelcome = true
	a.streaming = false
	a.searching = false
	a.searchQuery = ""
	a.searchSummarize = false
	a.summarizing = false
	a.compacting = false
	a.streamingRaw.Reset()
	a.thinkingRaw.Reset()
	a.streamCancel = nil
	a.pendingReadOnly = nil
	a.stashedToolResults = nil
	a.agentTodos = nil
	a.planFile = ""
	a.historyPos = -1
	a.input.SetValue("")
	a.input.Focus()
	a.saveButtons = nil
	a.setChatContent("")
}

func (a *App) saveChat() tea.Cmd {
	model := a.chatModel
	msgs := a.messagesForSave()
	title := a.sessionTitle
	limit := 0
	if a.cfg != nil {
		limit = a.cfg.HistoryLimit
	}
	return func() tea.Msg {
		err := storage.SaveSessionWithLimit(model, msgs, title, limit)
		return saveDoneMsg{err: err}
	}
}

func (a *App) sessionList() []storage.Session {
	n := len(a.hist.Sessions)
	out := make([]storage.Session, n)
	for i, s := range a.hist.Sessions {
		out[n-1-i] = s
	}
	return out
}

// visibleSessions is the list the sessions modal shows: saved sessions
// newest-first, narrowed to those matching the active fuzzy query (over
// title, model and message content).
func (a *App) visibleSessions() []storage.Session {
	sessions := a.sessionList()
	if a.sessionQuery == "" {
		return sessions
	}
	matched := make([]storage.Session, 0, len(sessions))
	for _, s := range sessions {
		if sessionMatches(a.sessionQuery, s) {
			matched = append(matched, s)
		}
	}
	return matched
}

// sessionMatches reports whether the fuzzy query hits a session's title,
// model or any message content.
func sessionMatches(q string, s storage.Session) bool {
	if fuzzyMatch(q, s.Title) || fuzzyMatch(q, s.Model) {
		return true
	}
	for _, m := range s.Messages {
		if fuzzyMatch(q, m.Content) {
			return true
		}
	}
	return false
}

func (a *App) restoreSession(s storage.Session) tea.Cmd {
	if a.voiceMode {
		a.stopVoiceActivity()
	}
	a.chatModel = s.Model
	a.sessionTitle = s.Title
	a.messages = messagesFromSession(s.Messages)
	a.pending = nil
	a.queue = nil
	a.sessionSearch = false
	a.sessionQuery = ""
	a.showWelcome = len(a.messages) == 0
	a.state = stateChatting
	a.input.Focus()
	a.input.SetValue("")
	a.errorMsg = ""
	a.streaming = false
	a.searching = false
	a.summarizing = false
	a.compacting = false
	a.streamingRaw.Reset()
	a.thinkingRaw.Reset()
	a.streamCancel = nil
	a.historyPos = -1
	a.persistConfig()
	a.refreshChatView()
	return nil
}

func (a *App) deleteSession(id string) {
	if err := storage.DeleteSession(id); err != nil {
		a.errorMsg = "Delete failed: " + err.Error()
		a.state = stateError
		a.errorConn = false
		return
	}
	a.hist, _ = storage.LoadHistory()
	sessions := a.visibleSessions()
	if a.sessionCursor > len(sessions)-1 {
		a.sessionCursor = len(sessions) - 1
	}
	if a.sessionCursor < 0 {
		a.sessionCursor = 0
	}
}

func messagesFromSession(msgs []ollama.Message) []ChatMessage {
	out := make([]ChatMessage, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, ChatMessage{Role: m.Role, Content: m.Content, Time: time.Now(), Attachments: m.Attachments})
	}
	return out
}
