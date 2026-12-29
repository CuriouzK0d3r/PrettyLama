package ui

import (
	"fmt"
	"time"

	"github.com/CuriouzK0d3r/PrettyLama/storage"
	"github.com/CuriouzK0d3r/PrettyLama/version"
	"github.com/CuriouzK0d3r/PrettyLama/voice"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/charmbracelet/bubbles/spinner"
)

// The Update loop: every Bubble Tea message is folded into App state
// here (keys, stream ticks, background results), then routed to the
// current screen's handlers.

func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width = msg.Width
		a.height = msg.Height
		a.chatView.Width = msg.Width
		a.chatView.Height = msg.Height - 5
		a.filePicker.SetHeight(a.filePickerHeight())
		iw := msg.Width - 30
		if iw < 24 {
			iw = 24
		}
		a.input.SetWidth(iw)
		a.input.SetHeight(1)
		a.composerH = 1
		a.ready = true
		a.refreshChatView()

	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			a.stopVoiceActivity()
			a.closeMCP()
			return a, tea.Quit

		case "ctrl+t":
			a.cycleTheme()
			return a, nil

		case "ctrl+h":
			a.showHelp = !a.showHelp
			if a.showHelp {
				a.modalScroll = 0
			}
			return a, nil

		case "ctrl+g":
			return a, a.toggleSelectMode()

		case "ctrl+v":
			return a, a.toggleVoiceMode()

		case "ctrl+a":
			// toggle agent mode from the chat; excluded while an approval
			// card is up (flipping mid-run would strand the queue)
			if (a.state == stateChatting || a.state == stateSaving) && !a.searching {
				return a, a.cmdAgent(nil)
			}
			return a, nil

		case "ctrl+l":
			// toggle plan mode (pLan); same guard as ctrl+a
			if (a.state == stateChatting || a.state == stateSaving) && !a.searching {
				a.togglePlanMode()
			}
			return a, nil
		}

		switch a.state {
		case stateModelPicker:
			return a, a.handleModelPickerKeys(msg)

		case stateChatting, stateSaving:
			cmd := a.handleChatKeys(msg)
			return a, cmd

		case stateSessions:
			return a, a.handleSessionKeys(msg)

		case stateFilePicker:
			return a, a.handleFilePickerKeys(msg)

		case stateToolApproval:
			return a, a.handleApprovalKeys(msg)

		case statePulling:
			return a, a.handlePullKeys(msg)

		case stateError:
			return a, a.handleErrorKeys(msg)
		}

	case tea.MouseMsg:
		if msg.Action == tea.MouseActionPress {
			switch msg.Button {
			case tea.MouseButtonWheelUp, tea.MouseButtonWheelDown:
				a.handleMouseWheel(msg.Button == tea.MouseButtonWheelUp)
				return a, nil
			case tea.MouseButtonLeft:
				if cmd := a.handleChatClick(msg.X, msg.Y); cmd != nil {
					return a, cmd
				}
			}
		}

	case spinner.TickMsg:
		var cmd tea.Cmd
		a.spinner, cmd = a.spinner.Update(msg)
		cmds = append(cmds, cmd)

	case modelListMsg:
		if msg.err != nil {
			a.errorMsg = msg.err.Error()
			a.state = stateError
			// a failed connection doubles as a host prompt: the error screen
			// lets the user type a new server address right there
			a.errorConn = true
			a.input.SetValue("")
			a.input.Focus()
			a.pendingRemoteNotice = ""
			return a, nil
		}
		a.models = msg.models
		a.filterModels()
		a.state = stateModelPicker

		// A model named on the command line (--model) wins; it applies only
		// to the first load, so a later /remote or refresh behaves as usual.
		if want := a.preferredModel; want != "" {
			a.preferredModel = ""
			if i := a.findModel(want); i >= 0 {
				cmd := a.selectModel(i)
				a.flushRemoteNotice()
				return a, cmd
			}
			a.flushRemoteNotice()
			a.pickerNotice = "model " + want + " not found on this server — pick one below"
			return a, nil
		}

		// Resume the last-used model when it is still available.
		if a.cfg != nil && a.cfg.LastModel != "" {
			if i := a.findModel(a.cfg.LastModel); i >= 0 {
				cmd := a.selectModel(i)
				a.flushRemoteNotice()
				return a, cmd
			}
		}
		a.flushRemoteNotice()

	case streamTickMsg:
		if msg.err != nil {
			// A dropped connection is retried automatically: the partial reply
			// is re-sent as the assistant turn so the model continues where it
			// left off. Compaction/summarization streams and user-requested stops
			// (esc) are never retried.
			if !a.compacting && !a.summarizing && !a.streamStopping && a.streamRetries < maxStreamRetries {
				a.streamRetries++
				if a.streamCancel != nil {
					a.streamCancel()
					a.streamCancel = nil
				}
				a.addSystemMessage(fmt.Sprintf("⚠ %s — resuming the reply (attempt %d of %d).", msg.err, a.streamRetries, maxStreamRetries))
				return a, a.resumeStream()
			}
			a.streaming = false
			a.streamCancel = nil
			if a.compacting {
				// the summarization pass failed: the transcript stays untouched
				// (the flags reset so auto-compact is not wedged)
				a.compacting = false
				a.compactStart, a.compactEnd = 0, 0
				a.resumeAfterCompact = false
				a.streamingRaw.Reset()
				a.thinkingRaw.Reset()
				a.addSystemMessage("⚠ Compact failed: " + msg.err.Error() + " — the transcript is unchanged.")
				a.refreshChatView()
				return a, a.voiceFinishStream()
			}
			a.streamErr = msg.err
			if a.summarizing && a.streamingRaw.Len() == 0 {
				// nothing to keep from the failed summarize; still reset the
				// flag so the status line unwedges
				a.summarizing = false
				a.thinkingRaw.Reset()
				return a, a.voiceFinishStream()
			}
			if a.streamingRaw.Len() > 0 {
				a.finalizeStreamMessage(nil)
			}
			return a, a.voiceFinishStream()
		}
		if msg.done {
			a.streamCancel = nil
			if a.agentMode && len(a.pendingToolCalls) > 0 && a.streaming {
				// The model asked for tools: record the turn, run them, and
				// feed the results back for another streaming pass. esc sets
				// a.streaming=false, so an aborted run falls through below.
				if a.agentRounds >= a.roundCap() {
					a.finalizeAgentTurn("not run — the agent hit its tool-round limit")
					a.messages = append(a.messages, ChatMessage{
						Role:    "system",
						Content: fmt.Sprintf("Agent stopped after %d tool rounds (press esc to abort a run sooner; /agent rounds <n> raises the cap).", a.roundCap()),
						Time:    time.Now(),
					})
					a.streaming = false
					a.appendRunSummary()
					a.refreshChatView()
					return a, a.voiceFinishStream()
				}
				a.agentRounds++
				cmd := a.finalizeAgentTurn("")
				if a.state == stateToolApproval {
					// a mutating call needs the user's yes/no — the loop
					// resumes from handleApprovalKeys once every verdict is in
					return a, nil
				}
				if cmd != nil {
					// read-only calls are running as commands; the loop
					// resumes from the toolDoneMsg drain
					return a, cmd
				}
				return a, a.startStream(a.buildAPIMessages())
			}
			a.streaming = false
			if a.compacting {
				// the summarization pass finished: swap the compacted span
				// for the [compact context] bubble instead of a normal reply
				a.compacting = false
				a.accumulateUsage(msg.stats)
				if msg.err != nil {
					a.addSystemMessage("⚠ Compact failed: " + msg.err.Error() + " — the transcript is unchanged.")
					a.compactStart, a.compactEnd = 0, 0
					a.refreshChatView()
					return a, a.voiceFinishStream()
				}
				a.finishCompact(a.streamingRaw.String())
				a.streamingRaw.Reset()
				a.thinkingRaw.Reset()
				a.refreshChatView()
				if a.resumeAfterCompact && !a.streamStopping {
					// the compact ran mid-send (auto-compact): the message that
					// triggered it still needs its reply
					a.resumeAfterCompact = false
					return a, a.startStream(a.buildAPIMessages())
				}
				a.resumeAfterCompact = false
				return a, a.voiceFinishStream()
			}
			if a.agentMode && a.agentRounds > 0 {
				a.appendRunSummary()
			}
			a.finalizeStreamMessage(msg.stats)
			// a queued follow-up sends automatically once the reply is done
			// (never right after a user-requested stop)
			return a, tea.Batch(a.voiceFinishStream(), a.flushQueue())
		}
		if len(msg.toolCalls) > 0 {
			a.pendingToolCalls = msg.toolCalls
			return a, a.waitForStream()
		}
		if msg.thinking != "" {
			a.thinkingRaw.WriteString(msg.thinking)
			return a, a.waitForStream()
		}
		if msg.content != "" {
			a.streamingRaw.WriteString(msg.content)
			a.voiceFeedStream(msg.content)
			a.refreshChatView()
		}
		return a, a.waitForStream()

	case voiceTranscriptMsg:
		return a, a.handleVoiceTranscript(msg)

	case voiceModelReadyMsg:
		return a, a.handleVoiceModelReady(msg)

	case voiceEventMsg:
		return a, a.handleVoiceEvent(msg)

	case time.Time:
		a.mascotFrame++
		cmds = append(cmds, a.tickMascot())
		if cmd := a.voiceReleaseCheck(); cmd != nil {
			cmds = append(cmds, cmd)
		}
		if a.voiceMode && a.voiceRec != nil && a.voiceRec.Recording() &&
			a.voiceRec.Elapsed() >= voice.MaxRecording {
			a.addSystemMessage("Recording capped at " + voice.MaxRecording.String() + " — transcribing.")
			cmds = append(cmds, a.voiceStopAndTranscribe())
		}

	case filesWalkedMsg:
		// background fuzzy-search index landed; ignore it if the user left
		// search mode (or moved the picker) before it finished
		if a.state == stateFilePicker && a.fpSearch && msg.root == a.fpWalkRoot {
			a.fpWalking = false
			a.fpWalkErr = ""
			if msg.err != nil {
				a.fpIndex = nil
				a.fpWalkErr = msg.err.Error()
			} else {
				a.fpIndex = msg.hits
			}
			a.refreshFilePickerMatches()
		}
		// the @-mention popup shares the walk: apply the result when a
		// token triggered it, regardless of picker state
		if a.atWalking && msg.root == a.atWalkRoot {
			a.atWalking = false
			a.atIndexed = true
			if msg.err != nil {
				a.atWalkErr = msg.err.Error()
			} else {
				a.atIndex = msg.hits
				a.atWalkErr = ""
			}
			a.syncMention()
		}

	case searchDoneMsg:
		if !a.searching {
			// stale completion after new chat / model switch
			return a, nil
		}
		a.searching = false
		a.searchSummarize = false
		if msg.err != nil {
			a.addSystemMessage("⚠ Search failed: " + msg.err.Error())
			return a, nil
		}
		a.messages = append(a.messages, ChatMessage{
			Role:    "search",
			Content: msg.query,
			Results: msg.results,
			Time:    time.Now(),
		})
		a.refreshChatView()

		if msg.summarize {
			return a, a.startSummarizeStream()
		}

	case pullEventMsg:
		if msg.done {
			// channel closed without a verdict — treat as canceled
			a.pullCancel = nil
			if a.state == statePulling {
				a.state = stateChatting
				a.pullName = ""
			}
			return a, nil
		}
		if msg.ev.Error != "" {
			a.pullCancel = nil
			a.state = stateChatting
			a.addSystemMessage("⚠ Pull failed: " + msg.ev.Error)
			a.pullName = ""
			return a, nil
		}
		if msg.ev.Status == "success" {
			a.pullCancel = nil
			name := a.pullName
			a.pullName = ""
			a.state = stateChatting
			a.addSystemMessage("✔ Pulled " + name + " — it should now be in the model picker.")
			return a, a.refreshModelsCmd()
		}
		a.updatePull(msg.ev)
		return a, a.waitForPull()

	case deleteDoneMsg:
		if msg.err != nil {
			a.addSystemMessage("⚠ Delete failed: " + msg.err.Error())
			return a, nil
		}
		a.addSystemMessage("Deleted " + msg.name + ".")
		return a, a.refreshModelsCmd()

	case showModelMsg:
		if msg.err != nil {
			a.addSystemMessage("⚠ Show failed: " + msg.err.Error())
			return a, nil
		}
		a.addSystemMessage(formatModelDetails(msg.name, msg.details))
		return a, nil

	case modelsRefreshMsg:
		if msg.err != nil {
			a.addSystemMessage("⚠ Could not refresh the model list: " + msg.err.Error())
			return a, nil
		}
		a.models = msg.models
		a.filterModels()
		return a, nil

	case toolDoneMsg:
		if a.stashedToolResults == nil {
			a.stashedToolResults = make(map[string]toolResult)
		}
		a.stashedToolResults[msg.tc.ID] = msg.result
		// Drain the queue head: results land in the transcript in the
		// original call order no matter when they finished.
		for len(a.pendingReadOnly) > 0 {
			head := a.pendingReadOnly[0]
			res, ok := a.stashedToolResults[head.ID]
			if !ok {
				break
			}
			a.pendingReadOnly = a.pendingReadOnly[1:]
			delete(a.stashedToolResults, head.ID)
			a.appendToolResult(head, res)
		}
		a.refreshChatView()
		if len(a.pendingReadOnly) == 0 && a.streaming && a.agentMode {
			return a, a.nextApprovalOrContinue()
		}
		return a, nil

	case saveDoneMsg:
		if msg.err != nil {
			a.errorMsg = fmt.Sprintf("Save failed: %v", msg.err)
			a.state = stateError
			a.errorConn = false
		} else {
			a.state = stateChatting
			a.hist, _ = storage.LoadHistory()
		}

	case psMsg:
		if msg.err != nil {
			a.addSystemMessage("⚠ /ps failed: " + msg.err.Error())
			return a, nil
		}
		a.addSystemMessage(formatRunningModels(msg.models))
		return a, nil

	case serverVersionMsg:
		if msg.err != nil {
			a.addSystemMessage("🦙 PrettyLama " + version.Version + "\n⚠ server version unavailable: " + msg.err.Error())
			a.refreshChatView()
			return a, nil
		}
		a.addSystemMessage("🦙 PrettyLama " + version.Version + " · ollama " + msg.version)
		a.refreshChatView()
		return a, nil

	case mcpReadyMsg:
		a.applyMCPConnect(msg)
		return a, nil

	case pasteDoneMsg:
		if msg.err != nil {
			a.addSystemMessage("⚠ Paste failed: " + msg.err.Error())
			return a, nil
		}
		a.pending = append(a.pending, msg.att)
		a.addSystemMessage(fmt.Sprintf("📋 Pasted image %s attached — it sends with your next message. ctrl+x removes it.",
			imageDims(msg.att)))
		a.refreshChatView()
		return a, nil

	case transcriptSavedMsg:
		if msg.err != nil {
			a.addSystemMessage("⚠ Export failed: " + msg.err.Error())
		} else {
			a.addSystemMessage("✓ Exported chat to " + tildePath(msg.path))
			a.refreshChatView()
		}
		return a, nil

	case responseSavedMsg:
		if msg.err != nil {
			a.setNotice("⚠ Save failed: "+msg.err.Error(), true)
		} else {
			a.setNotice("✓ Saved response to "+tildePath(msg.path), false)
		}

	}

	// While the file picker is open, forward messages it needs internally
	// (its directory-read results, window resizes) so its list stays live.
	if a.state == stateFilePicker {
		var cmd tea.Cmd
		a.filePicker, cmd = a.filePicker.Update(msg)
		cmds = append(cmds, cmd)
	}

	return a, tea.Batch(cmds...)
}
