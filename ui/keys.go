package ui

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/CuriouzK0d3r/PrettyLama/storage"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Key and mouse handling per screen state: chat, model picker, file
// browser, sessions, connection-error — plus mouse mode and prompt
// history helpers.

func (a *App) handleMouseWheel(up bool) {
	switch a.state {
	case stateChatting, stateSaving:
		if up {
			a.chatView.LineUp(a.chatView.MouseWheelDelta)
		} else {
			a.chatView.LineDown(a.chatView.MouseWheelDelta)
		}
	case stateModelPicker:
		if up {
			if a.cursor > 0 {
				a.cursor--
			}
		} else if a.cursor < len(a.filteredIdx)-1 {
			a.cursor++
		}
	}
}

// handleChatClick maps a left mouse click onto a response's save chip. It
// returns a command that exports the matching response to markdown, or nil
// when the click missed every chip.
func (a *App) handleChatClick(x, y int) tea.Cmd {
	if a.state != stateChatting && a.state != stateSaving {
		return nil
	}
	if len(a.saveButtons) == 0 {
		return nil
	}

	// The chat viewport sits directly under the status bar.
	top := lipgloss.Height(a.renderStatusBar(CurrentTheme))
	if y < top || y >= top+a.chatView.Height {
		return nil
	}

	contentLine := y - top + a.chatView.YOffset
	col := x - a.chatView.Style.GetPaddingLeft()
	for _, b := range a.saveButtons {
		if contentLine >= b.line && contentLine <= b.lineEnd && col >= b.colStart && col <= b.colEnd {
			return a.saveResponse(b.msgIdx)
		}
	}
	return nil
}

// saveResponse exports one assistant response to a markdown file on disk.
func (a *App) saveResponse(idx int) tea.Cmd {
	if idx < 0 || idx >= len(a.messages) || a.messages[idx].Role != "assistant" {
		return nil
	}
	content := a.messages[idx].Content
	model := a.chatModel
	return func() tea.Msg {
		path, err := storage.SaveResponseMarkdown(model, content)
		return responseSavedMsg{path: path, err: err}
	}
}

// setNotice shows a transient message in the input-area status line.

func (a *App) handleModelPickerKeys(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "up":
		if a.cursor > 0 {
			a.cursor--
		}
	case "down":
		if a.cursor < len(a.filteredIdx)-1 {
			a.cursor++
		}
	case "enter":
		// A filter box entry that starts with "/" runs as a slash command
		// instead of filtering — so /remote <host> can fix a bad server from
		// the picker, which is where a failed connection leaves the user.
		if text := strings.TrimSpace(a.searchInput); strings.HasPrefix(text, "/") {
			fields := strings.Fields(text)
			a.searchInput = ""
			a.filterModels()
			if strings.EqualFold(fields[0], "/remote") {
				return a.cmdRemote(fields[1:])
			}
			a.remoteFeedback("only /remote works in the model picker — " + remoteUsage)
			return nil
		}
		if len(a.filteredIdx) > 0 {
			return a.selectModel(a.filteredIdx[a.cursor])
		}
	case "esc":
		a.searchInput = ""
		a.filterModels()
		a.cursor = 0
	case "backspace":
		if len(a.searchInput) > 0 {
			// rune-based so backspacing after a multi-byte character removes
			// the whole character instead of truncating UTF-8 mid-sequence
			runes := []rune(a.searchInput)
			a.searchInput = string(runes[:len(runes)-1])
			a.filterModels()
			a.cursor = 0
		}
	default:
		// The filter eats every printable keystroke, so j/k (and every
		// other letter that appears in model names) types instead of
		// navigating — ↑↓ and the wheel move the selection. KeyRunes can
		// carry several characters at once (fast typing, bracketed paste),
		// which isPrintableSearchKey handles; a single-character check
		// silently dropped those.
		if s, ok := isPrintableSearchKey(msg); ok {
			a.searchInput += s
			a.filterModels()
			a.cursor = 0
		}
	}
	return nil
}

// openFilePicker switches to the file browser screen and loads its directory.
func (a *App) openFilePicker() tea.Cmd {
	a.state = stateFilePicker
	a.input.SetValue("")
	a.resetFilePickerSearch()
	a.filePicker.SetHeight(a.filePickerHeight())
	if em := a.enableMouse(); em != nil {
		return tea.Batch(em, a.filePicker.Init())
	}
	return a.filePicker.Init()
}

// filePickerHeight leaves room for the picker screen's header and footer.
func (a *App) filePickerHeight() int {
	h := a.height - 10
	if h < 3 {
		h = 3
	}
	return h
}

// resetFilePickerSearch clears all fuzzy-search state so the picker screen
// starts (or returns) in plain directory-browsing mode.
func (a *App) resetFilePickerSearch() {
	a.fpSearch = false
	a.fpQuery = ""
	a.fpIndex = nil
	a.fpWalking = false
	a.fpMatches = nil
	a.fpCursor = 0
	a.fpTop = 0
	a.fpWalkRoot = ""
	a.fpWalkErr = ""
}

// startFilePickerSearch enters the picker's fuzzy-search mode and kicks off
// a background walk of the current directory subtree.
func (a *App) startFilePickerSearch() tea.Cmd {
	a.fpSearch = true
	a.fpQuery = ""
	a.fpMatches = nil
	a.fpCursor = 0
	a.fpTop = 0
	a.fpWalking = true
	a.fpWalkRoot = a.filePicker.CurrentDirectory
	return walkFilesCmd(a.fpWalkRoot)
}

// refreshFilePickerMatches re-filters the walked index against the current
// query and clamps the cursor to the result window.
func (a *App) refreshFilePickerMatches() {
	a.fpMatches = filterFileHits(a.fpIndex, a.fpQuery, len(a.fpIndex))
	if a.fpCursor >= len(a.fpMatches) {
		a.fpCursor = len(a.fpMatches) - 1
	}
	if a.fpCursor < 0 {
		a.fpCursor = 0
	}
	a.fpTop = 0
}

// handleFilePickerSearchKeys drives the fuzzy-search overlay while it is
// active. Returns (cmd, handled); handled=false falls back to normal picker
// navigation (which only happens when search mode was just left).
func (a *App) handleFilePickerSearchKeys(msg tea.KeyMsg) (tea.Cmd, bool) {
	switch msg.String() {
	case "esc":
		// back to plain browsing; a second esc (handled by the caller)
		// returns to chat
		a.resetFilePickerSearch()
		return nil, true

	case "up", "ctrl+p":
		if a.fpCursor > 0 {
			a.fpCursor--
		}
		return nil, true

	case "down", "ctrl+n":
		if a.fpCursor < len(a.fpMatches)-1 {
			a.fpCursor++
		}
		return nil, true

	case "enter":
		if a.fpCursor < len(a.fpMatches) {
			a.attachPending(a.fpMatches[a.fpCursor].abs)
		}
		return nil, true

	case "backspace":
		if len(a.fpQuery) > 0 {
			runes := []rune(a.fpQuery)
			a.fpQuery = string(runes[:len(runes)-1])
			a.refreshFilePickerMatches()
		}
		return nil, true

	default:
		if s, ok := isPrintableSearchKey(msg); ok {
			a.fpQuery += s
			a.refreshFilePickerMatches()
			return nil, true
		}
	}
	// unhandled keys (pgup/pgdown, ctrl combos…) keep their default meaning
	return nil, false
}

// handleFilePickerKeys drives the embedded file picker. Selecting a file
// attaches it and keeps the picker open (multi-select); esc returns to chat.
// Pressing / opens fuzzy search over the current directory subtree.
func (a *App) handleFilePickerKeys(msg tea.KeyMsg) tea.Cmd {
	if a.fpSearch {
		if cmd, handled := a.handleFilePickerSearchKeys(msg); handled {
			return cmd
		}
		return nil
	}

	if msg.String() == "esc" {
		a.state = stateChatting
		a.input.Focus()
		return nil
	}

	// digit keys detach pending attachments straight from the tray chips
	// (1–9 remove that numbered chip, 0 clears the tray); while fuzzy
	// search is active digits type into the query instead
	if n := pickerDetachKey(msg.String()); n != 0 && len(a.pending) > 0 {
		if n == -1 {
			a.detachPending("all")
		} else {
			a.detachPending(strconv.Itoa(n))
		}
		return nil
	}

	if s, ok := isPrintableSearchKey(msg); ok && s == "/" {
		return a.startFilePickerSearch()
	}

	var cmd tea.Cmd
	a.filePicker, cmd = a.filePicker.Update(msg)

	if didSelect, path := a.filePicker.DidSelectFile(msg); didSelect {
		a.attachPending(path)
	}
	if didDisabled, path := a.filePicker.DidSelectDisabledFile(msg); didDisabled {
		a.addSystemMessage("Can't attach " + filepath.Base(path) + " — unsupported file type.")
	}

	return cmd
}

// attachPending reads a file and adds it to the pending tray, reporting
// failures as system messages.
func (a *App) attachPending(path string) {
	att, err := readAttachment(path)
	if err != nil {
		a.addSystemMessage("⚠ " + err.Error())
		return
	}
	for _, p := range a.pending {
		if p.Path == att.Path {
			a.addSystemMessage(att.Name + " is already attached.")
			return
		}
	}
	a.pending = append(a.pending, att)
}

func (a *App) handleChatKeys(msg tea.KeyMsg) tea.Cmd {
	if a.showHelp {
		// the help overlay swallows everything except esc (ctrl+h toggles
		// at the app level) and its own scroll keys so the composer isn't
		// typed into behind it
		if msg.String() == "esc" {
			a.showHelp = false
			a.refreshChatView()
			return nil
		}
		if a.handleModalKeys(msg) {
			return nil
		}
		return nil
	}

	// the transcript search overlay owns the keyboard while open: ↑↓ and
	// ctrl+n/ctrl+p are match navigation here, so it must be checked before
	// the palette's ctrl+p handling
	if a.transcriptSearch {
		cmd, handled := a.handleTranscriptSearchKeys(msg)
		if handled {
			return cmd
		}
		return nil
	}

	// ctrl+p opens/closes the command palette; while open it owns the keys
	if msg.String() == "ctrl+p" {
		if a.paletteOpen {
			a.paletteOpen = false
			a.refreshChatView()
		} else {
			a.openPalette()
		}
		return nil
	}
	if a.paletteOpen {
		cmd, handled := a.handlePaletteKeys(msg)
		if handled {
			return cmd
		}
		return nil
	}

	if a.voiceMode {
		if cmd, handled := a.handleVoiceKeys(msg); handled {
			return cmd
		}
	}

	if msg.String() == "esc" && (a.streaming || a.summarizing) {
		a.stopStream()
		return nil
	}

	// /delete confirmation owns y/n/esc until answered; any other key
	// keeps waiting so the composer isn't typed into mid-confirmation.
	if a.deleteConfirm != "" {
		switch msg.String() {
		case "y":
			return a.runDeleteModel(a.deleteConfirm)
		case "n", "esc":
			a.deleteConfirm = ""
			a.addSystemMessage("Delete canceled.")
			return nil
		}
		return nil
	}

	// /compact preview confirmation: y runs the armed compaction, anything
	// else dismisses it.
	if a.compactArmed {
		switch msg.String() {
		case "y":
			return a.runCompact()
		case "n", "esc":
			a.compactArmed = false
			a.addSystemMessage("Compaction canceled — the transcript is unchanged.")
			return nil
		}
		return nil
	}

	// the @-mention popup owns ↑↓ (over history recall), enter/tab (over
	// send/autocomplete) and esc while it is showing matches
	if cmd, handled := a.handleMentionKeys(msg); handled {
		return cmd
	}

	switch msg.String() {
	case "up":
		// Terminal-style history: plain ↑ recalls the previously sent prompt
		// while the composer is active; while streaming/searching the input is
		// frozen, so ↑ keeps its scroll role (pgup/pgdn + wheel always scroll).
		if !a.streaming && !a.searching {
			a.historyPrev()
			return nil
		}
		a.chatView.LineUp(1)
		return nil

	case "down":
		if !a.streaming && !a.searching {
			a.historyNext()
			return nil
		}
		a.chatView.LineDown(1)
		return nil

	case "pgup":
		a.chatView.PageUp()
		return nil

	case "pgdown":
		a.chatView.PageDown()
		return nil
	}

	// While a reply streams (or a search runs) the composer stays alive so
	// follow-ups can be drafted: enter queues plain text for automatic
	// sending, typing keeps flowing into the composer, and everything else
	// stays inert until the stream finishes.
	if a.streaming || a.searching {
		switch msg.String() {
		case "enter":
			if a.searching {
				return nil
			}
			text := strings.TrimSpace(a.input.Value())
			if text == "" || strings.HasPrefix(text, "/") {
				// commands and empty sends wait for the stream to finish
				return nil
			}
			a.queue = append(a.queue, text)
			a.input.SetValue("")
			a.historyPos = -1
			a.refreshChatView()
			return nil
		case "tab", "ctrl+r", "ctrl+e", "ctrl+j", "ctrl+n", "ctrl+s",
			"ctrl+u", "ctrl+x", "ctrl+y", "alt+ctrl+v":
			return nil
		}
		if a.searching {
			return nil
		}
		// plain typing reaches the composer (the @-mention popup keeps
		// working because its keys are handled above)
		a.tabMatches = nil
		a.historyPos = -1
		var cmd tea.Cmd
		a.input, cmd = a.input.Update(msg)
		return tea.Batch(cmd, a.syncMention())
	}

	switch msg.String() {
	case "enter":
		a.tabMatches = nil
		a.historyPos = -1
		if strings.HasPrefix(strings.TrimSpace(a.input.Value()), "/") {
			return a.SlashCommand()
		}
		if a.state == stateModelPicker {
			return nil
		}
		return a.sendMessage()

	case "ctrl+n":
		a.newChat()
		return nil

	case "ctrl+j":
		// ctrl+m cannot reach the app: terminals send Ctrl+M as the Enter
		// byte (0x0D), so the old binding dead-ended into send-message.
		// ctrl+j (0x0A) is the closest free chord that actually arrives.
		a.state = stateModelPicker
		a.searchInput = ""
		a.cursor = 0
		a.filterModels()
		return a.enableMouse()

	case "ctrl+s":
		a.state = stateSaving
		return a.saveChat()

	case "tab":
		return a.handleTabComplete()

	case "ctrl+u":
		a.input.Reset()
		a.pending = nil
		return nil

	case "ctrl+x":
		if len(a.pending) > 0 {
			a.pending = a.pending[:len(a.pending)-1]
		}
		return nil

	case "ctrl+r":
		return a.regenerate()

	case "ctrl+e":
		return a.editLastMessage()

	case "ctrl+y":
		a.copyLastAssistant()
		return nil

	case "alt+ctrl+v":
		// terminals deliver ctrl+alt+v as alt+ctrl+v (see bubbletea Key.String)
		return a.cmdPaste(nil)

	case "ctrl+f":
		a.openTranscriptSearch()
		return nil

	case "ctrl+up":
		a.historyPrev()
		return nil

	case "ctrl+down":
		a.historyNext()
		return nil

	default:
		a.tabMatches = nil
		a.historyPos = -1
		var cmd tea.Cmd
		a.input, cmd = a.input.Update(msg)
		return tea.Batch(cmd, a.syncMention())
	}
}

var slashCommands = []string{
	"/model", "/theme", "/clear", "/new", "/system",
	"/search", "/file", "/detach", "/remote", "/help", "/quit", "/exit", "/save", "/models",
	"/sessions", "/history", "/copy", "/select", "/think", "/nothink", "/voice", "/agent", "/plan",
	"/ctx", "/compact", "/edit", "/skill", "/skills",
	"/pull", "/delete", "/show", "/usage", "/ps", "/version", "/mcp",
	"/export", "/paste", "/apikey",
	"/temp", "/top-p", "/top-k", "/seed", "/num-predict", "/repeat-penalty",
}

func (a *App) handleTabComplete() tea.Cmd {
	text := a.input.Value()

	if strings.HasPrefix(text, "/") {
		if a.tabMatches == nil || len(a.tabMatches) == 0 {
			a.tabMatches = nil
			for _, cmd := range slashCommands {
				if strings.HasPrefix(cmd, text) {
					a.tabMatches = append(a.tabMatches, cmd)
				}
			}
			a.tabIndex = 0
		} else {
			a.tabIndex = (a.tabIndex + 1) % len(a.tabMatches)
		}

		if len(a.tabMatches) > 0 {
			a.input.SetValue(a.tabMatches[a.tabIndex] + " ")
			a.input.CursorEnd()
		}
		return nil
	}

	a.tabMatches = nil
	return nil
}

func (a *App) handleErrorKeys(msg tea.KeyMsg) tea.Cmd {
	if !a.errorConn {
		// plain errors (save/delete failures) keep the dismiss-only flow
		if msg.String() == "enter" || msg.String() == "esc" {
			a.errorMsg = ""
			a.state = stateModelPicker
		}
		return nil
	}

	switch msg.String() {
	case "esc":
		a.input.SetValue("")
		a.errorMsg = ""
		a.errorConn = false
		a.state = stateModelPicker
		return nil

	case "enter":
		text := strings.TrimSpace(a.input.Value())
		a.input.SetValue("")
		if text == "" {
			a.errorMsg = ""
			a.errorConn = false
			a.state = stateModelPicker
			return nil
		}
		if strings.HasPrefix(text, "/") {
			fields := strings.Fields(text)
			if strings.EqualFold(fields[0], "/remote") {
				return a.cmdRemote(fields[1:])
			}
			a.errorMsg = "only /remote works here — " + remoteUsage
			return nil
		}
		// bare text is taken as the new host address
		return a.cmdRemote([]string{text})
	}

	var cmd tea.Cmd
	a.input, cmd = a.input.Update(msg)
	return cmd
}

// reloadModels restarts model discovery against the current server, mirroring
// app startup.

func (a *App) toggleSelectMode() tea.Cmd {
	if a.selectMode {
		return a.enableMouse()
	}
	a.selectMode = true
	return func() tea.Msg { return tea.DisableMouse() }
}

// enableMouse re-enables cell-motion mouse tracking after leaving selection
// mode, so wheel scrolling and mouse navigation resume.
func (a *App) enableMouse() tea.Cmd {
	if !a.selectMode {
		return nil
	}
	a.selectMode = false
	return func() tea.Msg { return tea.EnableMouseCellMotion() }
}

// regenerate drops the last assistant turn and re-sends the most recent user
// prompt so the model can produce a fresh answer.

func (a *App) pushHistory(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	if len(a.history) > 0 && a.history[len(a.history)-1] == text {
		return
	}
	a.history = append(a.history, text)
	if len(a.history) > 100 {
		a.history = a.history[len(a.history)-100:]
	}
	a.historyPos = -1
}

func (a *App) historyPrev() {
	if len(a.history) == 0 {
		return
	}
	if a.historyPos == -1 {
		a.historyDraft = a.input.Value()
		a.historyPos = len(a.history) - 1
	} else if a.historyPos > 0 {
		a.historyPos--
	}
	a.input.SetValue(a.history[a.historyPos])
	a.input.CursorEnd()
}

func (a *App) historyNext() {
	if a.historyPos == -1 {
		return
	}
	if a.historyPos < len(a.history)-1 {
		a.historyPos++
		a.input.SetValue(a.history[a.historyPos])
		a.input.CursorEnd()
	} else {
		a.historyPos = -1
		a.input.SetValue(a.historyDraft)
	}
}

// sessionList returns saved sessions newest-first for display.

func (a *App) handleSessionKeys(msg tea.KeyMsg) tea.Cmd {
	// one-key delete confirmation owns y/n/esc until answered
	if a.sessionDeleteArmed {
		switch msg.String() {
		case "y":
			a.sessionDeleteArmed = false
			if sessions := a.visibleSessions(); len(sessions) > 0 {
				a.deleteSession(sessions[a.sessionCursor].ID)
			}
		case "n", "esc":
			a.sessionDeleteArmed = false
		}
		return nil
	}

	// fuzzy search owns typing: printable keys extend the query, backspace
	// trims it, esc clears it (or closes the modal when already empty);
	// ↑↓/enter keep their navigation meaning so results can be selected
	if a.sessionSearch {
		switch msg.String() {
		case "up", "down", "enter":
			// handled by the shared navigation below
		case "esc":
			a.sessionSearch = false
			a.sessionQuery = ""
			a.sessionCursor = 0
			return nil
		case "backspace":
			r := []rune(a.sessionQuery)
			if len(r) > 0 {
				a.sessionQuery = string(r[:len(r)-1])
				a.sessionCursor = 0
			}
			return nil
		default:
			if s, ok := isPrintableSearchKey(msg); ok {
				a.sessionQuery += s
				a.sessionCursor = 0
			}
			return nil
		}
	}

	sessions := a.visibleSessions()
	switch msg.String() {
	case "up", "k":
		if a.sessionCursor > 0 {
			a.sessionCursor--
		}
	case "down", "j":
		if a.sessionCursor < len(sessions)-1 {
			a.sessionCursor++
		}
	case "pgup", "pgdn", "home", "end":
		// long lists scroll; ↑↓ stay on the cursor
		a.handleModalKeys(msg)
	case "/":
		a.sessionSearch = true
		a.sessionQuery = ""
		a.sessionCursor = 0
	case "p":
		if len(sessions) > 0 {
			s := sessions[a.sessionCursor]
			if err := storage.SetSessionPinned(s.ID, !s.Pinned); err != nil {
				a.addSystemMessage("⚠ Pin failed: " + err.Error())
				return nil
			}
			a.hist, _ = storage.LoadHistory()
		}
	case "enter":
		if len(sessions) > 0 {
			return a.restoreSession(sessions[a.sessionCursor])
		}
	case "d":
		if len(sessions) > 0 {
			a.sessionDeleteArmed = true
		}
	case "esc":
		a.sessionDeleteArmed = false
		a.sessionSearch = false
		a.sessionQuery = ""
		a.state = stateChatting
		return nil
	}
	return nil
}
