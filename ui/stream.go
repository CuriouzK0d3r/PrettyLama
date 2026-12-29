package ui

import (
	"context"
	"fmt"
	"github.com/CuriouzK0d3r/PrettyLama/ollama"
	"strings"
	"time"

	"github.com/atotto/clipboard"
	tea "github.com/charmbracelet/bubbletea"
)

// Chat streaming lifecycle: sending a turn, waiting for stream ticks,
// auto-resume after a dropped connection, usage accounting, stopping,
// and regenerating.

func (a *App) sendMessage() tea.Cmd {
	text := strings.TrimSpace(a.input.Value())
	if (text == "" && len(a.pending) == 0) || a.streaming {
		return nil
	}
	a.input.SetValue("")
	return a.sendText(text)
}

// sendText appends a user turn (with whatever sits in the attachment tray)
// and starts the reply stream. It backs both composer sends and the automatic
// flush of queued follow-ups.
func (a *App) sendText(text string) tea.Cmd {
	a.showWelcome = false
	if hasImageAttachments(a.pending) && !looksLikeVisionModel(a.chatModel) {
		a.addSystemMessage("⚠ " + a.chatModel + " may not support images — vision models like llava, llama3.2-vision or qwen2.5-vl work best.")
	}
	a.pendingReadOnly = nil
	a.stashedToolResults = nil
	a.agentTodos = nil
	a.runChanges = nil
	a.planFile = ""
	a.runChangesSummarized = false

	msg := ChatMessage{
		Role:        "user",
		Content:     text,
		Time:        time.Now(),
		Attachments: a.pending,
	}
	a.messages = append(a.messages, msg)
	a.pending = nil

	a.pushHistory(text)

	if cmd := a.maybeAutoCompact(); cmd != nil {
		return cmd
	}

	return a.startStream(a.buildAPIMessages())
}

// flushQueue sends the next queued follow-up once a reply has finished; a
// no-op while anything else is in flight or right after the user pressed
// esc to stop generation.
func (a *App) flushQueue() tea.Cmd {
	if a.streaming || a.searching || a.streamStopping || len(a.queue) == 0 {
		return nil
	}
	text := a.queue[0]
	a.queue = a.queue[1:]
	return a.sendText(text)
}

// maxStreamRetries bounds the automatic resume attempts after a dropped
// connection; the turn fails for good once it is exhausted.
const maxStreamRetries = 2

func (a *App) startStream(apiMessages []ollama.Message) tea.Cmd {
	a.streaming = true
	a.streamingRaw.Reset()
	a.thinkingRaw.Reset()
	a.streamErr = nil
	a.streamRetries = 0
	a.streamStopping = false
	a.streamMsgs = apiMessages
	a.mascotFrame = 0

	a.refreshChatView()

	return a.launchStream(apiMessages)
}

// launchStream starts the streamer goroutine for apiMessages and hands the
// first event back to the Update loop.
func (a *App) launchStream(apiMessages []ollama.Message) tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	a.streamCancel = cancel
	a.streamChan = make(chan ollama.StreamEvent, 100)
	// snapshot the request shape now: the Update loop may mutate app state
	// (theme/model/MCP tools) while the stream runs, and a retry must reuse
	// the same tool list and options as the first attempt
	tools := a.agentToolset()
	opts := a.streamOptions()
	model := a.chatModel
	noThink := a.noThink
	go func() {
		a.streamer(ctx, model, apiMessages, noThink, tools, a.streamChan, opts...)
	}()

	return a.waitForStream()
}

// resumeStream re-issues the current turn after a dropped connection: the
// partial reply already in the bubble is appended as the assistant turn so
// the model continues where it left off, and new tokens keep accumulating
// into the same bubble.
func (a *App) resumeStream() tea.Cmd {
	msgs := make([]ollama.Message, len(a.streamMsgs), len(a.streamMsgs)+1)
	copy(msgs, a.streamMsgs)
	if partial := strings.TrimSpace(a.streamingRaw.String()); partial != "" {
		msgs = append(msgs, ollama.Message{Role: "assistant", Content: partial})
	}
	return a.launchStream(msgs)
}

func (a *App) buildAPIMessages() []ollama.Message {
	apiMsgs := make([]ollama.Message, 0, len(a.messages)+2)
	if a.systemPrompt != "" {
		apiMsgs = append(apiMsgs, ollama.Message{
			Role:    "system",
			Content: a.systemPrompt,
		})
	}
	if a.agentMode {
		apiMsgs = append(apiMsgs, ollama.Message{
			Role:    "system",
			Content: a.agentPrompt(),
		})
	}
	apiMsgs = append(apiMsgs, a.activeSkillMessages()...)

	// Mark tool-round boundaries so old tool results can be elided from the
	// API payload (the on-screen transcript keeps everything). An assistant
	// message with tool calls starts a round; subsequent tool messages belong
	// to it until the next assistant message.
	roundStart := make([]int, len(a.messages)) // index of the round head (assistant msg) per message
	type roundInfo struct {
		msgIdx   int // index in a.messages of the assistant message opening the round
		apiStart int // index in apiMsgs where the round begins (after system msgs)
	}
	var rounds []roundInfo
	var notices []string
	for i := range a.messages {
		m := &a.messages[i]
		roundStart[i] = -1
		switch m.Role {
		case "system":
			continue
		case "search":
			apiMsgs = append(apiMsgs, ollama.Message{
				Role:    "user",
				Content: searchContext(*m),
			})
		default:
			if len(m.ToolCalls) > 0 {
				rounds = append(rounds, roundInfo{msgIdx: i, apiStart: len(apiMsgs)})
			}
			if m.Role == "tool" && len(rounds) > 0 {
				roundStart[i] = len(rounds) - 1
			}
			msg := ollama.Message{
				Role:    m.Role,
				Content: m.Content + attachmentContext(*m),
			}
			if len(m.ToolCalls) > 0 {
				msg.ToolCalls = m.ToolCalls
			}
			if m.ToolCallID != "" {
				msg.ToolCallID = m.ToolCallID
			}
			if m.Name != "" {
				msg.Name = m.Name
			}
			if hasImageAttachments(m.Attachments) {
				images, missing := imageBases(m.Attachments)
				msg.Images = images
				for _, name := range missing {
					notices = append(notices, "⚠ Image "+name+" is no longer available — skipped.")
				}
			}
			apiMsgs = append(apiMsgs, msg)
		}
	}

	// Elide tool results belonging to all but the most recent rounds; also
	// cap any kept result at agentToolResultAPICap bytes. The role structure
	// Ollama expects (one tool message per tool call) is preserved.
	if len(rounds) > agentToolRoundsKept {
		cutoff := rounds[len(rounds)-agentToolRoundsKept].msgIdx
		for i := range a.messages {
			r := roundStart[i]
			if r < 0 || rounds[r].msgIdx >= cutoff {
				continue
			}
			m := &a.messages[i]
			if m.Role != "tool" {
				continue
			}
			apiMsgs[rounds[r].apiStart+1+(i-rounds[r].msgIdx-1)].Content = elideToolContent(m.Content, m.Name, false)
		}
	}
	// Cap any kept (verbatim) tool result at agentToolResultAPICap bytes;
	// already-elided stubs are left alone.
	for i, api := range apiMsgs {
		if api.Role != "tool" || strings.HasPrefix(api.Content, "[previous ") {
			continue
		}
		apiMsgs[i].Content = elideToolContent(api.Content, api.Name, true)
	}

	for _, n := range notices {
		a.addSystemMessage(n)
	}

	return apiMsgs
}

// hasImageAttachments reports whether any attachment is an image.
func hasImageAttachments(atts []ollama.Attachment) bool {
	for _, att := range atts {
		if att.Kind == "image" {
			return true
		}
	}
	return false
}

const searchContextLimit = 4000

func searchContext(m ChatMessage) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Web search results for %q:\n", m.Content)
	for _, r := range m.Results {
		fmt.Fprintf(&sb, "- %s — %s\n%s\n\n", r.Title, r.URL, strings.TrimSpace(r.Content))
		if sb.Len() > searchContextLimit {
			break
		}
	}
	return sb.String()
}

func (a *App) messagesForSave() []ollama.Message {
	msgs := make([]ollama.Message, 0, len(a.messages))
	for _, m := range a.messages {
		if m.Role == "search" {
			continue
		}
		msgs = append(msgs, ollama.Message{Role: m.Role, Content: m.Content, Attachments: m.Attachments})
	}
	return msgs
}

func (a *App) waitForStream() tea.Cmd {
	return func() tea.Msg {
		evt, ok := <-a.streamChan
		if !ok {
			return streamTickMsg{done: true, stats: evt.Stats}
		}
		if evt.Error != nil {
			return streamTickMsg{err: evt.Error, stats: evt.Stats}
		}
		if len(evt.ToolCalls) > 0 {
			return streamTickMsg{toolCalls: evt.ToolCalls}
		}
		if evt.Thinking != "" {
			return streamTickMsg{thinking: evt.Thinking}
		}
		if evt.Content == "" {
			return streamTickMsg{}
		}
		return streamTickMsg{content: evt.Content}
	}
}

// accumulateUsage folds a reply's counters into the session totals shown by
// /usage. Streaming errors carry no stats; nil is a no-op.
func (a *App) accumulateUsage(stats *ollama.Stats) {
	if stats == nil {
		return
	}
	a.usagePrompt += stats.PromptEvalCount
	a.usageEval += stats.EvalCount
}

func (a *App) finalizeStreamMessage(stats *ollama.Stats) {
	a.accumulateUsage(stats)
	content := strings.TrimSpace(a.streamingRaw.String())

	if content != "" {
		a.messages = append(a.messages, ChatMessage{
			Role:     "assistant",
			Content:  content,
			Time:     time.Now(),
			Stats:    stats,
			Thinking: thinkingSummary(a.thinkingRaw.String()),
		})
	}

	a.streamingRaw.Reset()
	a.thinkingRaw.Reset()
	a.streamCancel = nil
	a.summarizing = false
	a.compacting = false
	a.refreshChatView()
}

// finalizeAgentTurn records an assistant turn that requested tools and
// dispatches them: read-only tools run as commands (their results return
// via toolDoneMsg), mutating ones enter the approval queue (unless policy
// allows them straight through). denialNote, when set, replaces every tool
// result this round (used when the run hits its round cap). The returned
// command carries the in-flight read-only executions; the loop resumes from
// the toolDoneMsg drain, the approval flow, or a fresh stream.
func (a *App) finalizeAgentTurn(denialNote string) tea.Cmd {
	content := strings.TrimSpace(a.streamingRaw.String())

	calls := a.pendingToolCalls
	for i := range calls {
		if calls[i].ID == "" {
			calls[i].ID = fmt.Sprintf("call_%d", len(a.messages)+i)
		}
	}

	a.messages = append(a.messages, ChatMessage{
		Role:      "assistant",
		Content:   content,
		Time:      time.Now(),
		ToolCalls: calls,
		Thinking:  thinkingSummary(a.thinkingRaw.String()),
	})

	a.streamingRaw.Reset()
	a.thinkingRaw.Reset()
	a.pendingToolCalls = nil

	if len(calls) == 0 {
		a.refreshChatView()
		return nil
	}

	if denialNote != "" {
		for i := range calls {
			a.appendToolResult(calls[i], okResult(denialNote))
		}
		a.refreshChatView()
		return nil
	}

	// Dispatch every call: mutating ones that need approval queue for the
	// user's verdict; everything else runs. Read-only tools execute as
	// commands so a slow web_search never freezes the loop; mutating tools
	// stay synchronous (fast file ops, and snapshot-then-execute keeps its
	// ordering with the undo stack).
	var cmds []tea.Cmd
	for i := range calls {
		name := calls[i].Function.Name
		if a.isMutatingTool(name) && a.toolNeedsApproval(name) {
			a.approvalQueue = append(a.approvalQueue, calls[i])
			continue
		}
		if a.isMutatingTool(name) {
			a.takeUndoSnapshot(calls[i])
			a.appendToolResult(calls[i], a.runTool(calls[i]))
			continue
		}
		a.pendingReadOnly = append(a.pendingReadOnly, calls[i])
		cmds = append(cmds, func() tea.Msg {
			return toolDoneMsg{tc: calls[i], result: a.runTool(calls[i])}
		})
	}
	a.refreshChatView()

	if len(a.approvalQueue) > 0 {
		next := a.approvalQueue[0]
		a.approvalQueue = a.approvalQueue[1:]
		a.approvalCurrent = &next
		a.state = stateToolApproval
		a.refreshChatView()
		return nil
	}
	if len(a.pendingReadOnly) > 0 {
		// The loop resumes from the toolDoneMsg drain.
		return tea.Batch(cmds...)
	}
	return nil
}

// appendToolResult adds a tool's outcome to the transcript. For mutating
// tools a snapshot was already taken at approval time, so a subsequent
// /agent undo reverts even if this result reports a failure.
func (a *App) appendToolResult(tc ollama.ToolCall, result toolResult) {
	a.messages = append(a.messages, ChatMessage{Role: "tool", Content: result.Output, Time: time.Now(), ToolCallID: tc.ID, Name: tc.Function.Name})
}

func (a *App) streamOptions() []ollama.Option {
	opts := ollama.OptionFromConfig(a.keepAlive, a.numCtx)
	if a.temp != 0 {
		opts = append(opts, ollama.WithTemperature(a.temp))
	}
	if a.topP != 0 {
		opts = append(opts, ollama.WithTopP(a.topP))
	}
	if a.topK > 0 {
		opts = append(opts, ollama.WithTopK(a.topK))
	}
	if a.seed != 0 {
		opts = append(opts, ollama.WithSeed(a.seed))
	}
	if a.numPredict > 0 {
		opts = append(opts, ollama.WithNumPredict(a.numPredict))
	}
	if a.repeatPenalty != 0 {
		opts = append(opts, ollama.WithRepeatPenalty(a.repeatPenalty))
	}
	return opts
}

func (a *App) stopStream() {
	// mark the stop so the completion path neither retries a dropped stream
	// nor auto-sends a queued follow-up
	a.streamStopping = true
	if a.streamCancel != nil {
		a.streamCancel()
		a.streamCancel = nil
	}
}

// toggleSelectMode switches the terminal's native mouse selection on or off.
// While on, the mouse is released to the terminal so text can be dragged and
// copied with the terminal's own shortcut; press ctrl+g (or run /select) again
// to resume mouse scrolling.

func (a *App) regenerate() tea.Cmd {
	if a.streaming || a.searching {
		return nil
	}
	if a.voiceMode {
		a.stopVoiceActivity()
	}

	lastUser := -1
	for i := len(a.messages) - 1; i >= 0; i-- {
		if a.messages[i].Role == "user" {
			lastUser = i
			break
		}
	}
	if lastUser < 0 {
		return nil
	}

	prompt := a.messages[lastUser]
	a.messages = a.messages[:lastUser]
	a.messages = append(a.messages, ChatMessage{
		Role:        "user",
		Content:     prompt.Content,
		Time:        time.Now(),
		Attachments: prompt.Attachments,
	})
	a.showWelcome = false
	a.input.SetValue("")
	a.refreshChatView()

	return a.startStream(a.buildAPIMessages())
}

func (a *App) lastAssistantContent() string {
	for i := len(a.messages) - 1; i >= 0; i-- {
		if a.messages[i].Role == "assistant" {
			return a.messages[i].Content
		}
	}
	return ""
}

func (a *App) copyLastAssistant() {
	content := a.lastAssistantContent()
	if content == "" {
		a.addSystemMessage("Nothing to copy yet.")
		return
	}
	if err := clipboard.WriteAll(content); err != nil {
		a.addSystemMessage("⚠ Copy failed: " + err.Error())
		return
	}
	a.addSystemMessage("Copied last response to clipboard.")
}
