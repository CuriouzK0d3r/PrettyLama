package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"

	tea "github.com/charmbracelet/bubbletea"
)

// compactPrefix marks the assistant-role summary bubble that replaces the
// compacted span of the transcript.
const compactPrefix = "[compact context]"

const compactInstruction = "Summarize the conversation so far into a compact context block the assistant can continue from. Preserve: user goals, decisions, file paths, open todos, current task. Omit small talk."

const compactUsage = "Usage: /compact [n|keep|status|--off|--on] — n: keep the last n turns verbatim and summarize the rest · bare /compact: summarize everything · --on/--off: toggle auto-compact (runs when the estimate passes 24k tokens) · --status: show the current estimate."

// autoCompactTokenThreshold is the rough char/4 estimate beyond which
// auto-compact fires.
const autoCompactTokenThreshold = 24_000

// estimateTokens is a cheap char/4 context-size estimate (no tiktoken dep).
// Search blocks and attachments count toward the payload the model sees, so
// they are included via the same shaping buildAPIMessages uses.
func (a *App) estimateTokens() int {
	total := 0
	for i := range a.messages {
		m := &a.messages[i]
		if m.Role == "system" {
			continue
		}
		switch m.Role {
		case "search":
			total += len(searchContext(*m))
		default:
			total += len(m.Content) + len(attachmentContext(*m))
		}
	}
	if a.systemPrompt != "" {
		total += len(a.systemPrompt)
	}
	if a.agentMode {
		total += len(a.agentPrompt())
	}
	return total / 4
}

// estimateSpanTokens is estimateTokens restricted to a message range, used
// by the /compact preview to show what a run would summarize.
func (a *App) estimateSpanTokens(start, end int) int {
	total := 0
	for i := start; i < end; i++ {
		m := &a.messages[i]
		switch m.Role {
		case "search":
			total += len(searchContext(*m))
		default:
			total += len(m.Content) + len(attachmentContext(*m))
		}
	}
	return total / 4
}

// compactableSpan returns the index range [start, end) of a.messages that a
// compaction would replace: everything except system notes and the trailing
// keep turns. A turn starts at a user message (anything between two user
// messages — tool rows, search blocks — belongs to the older turn).
// keepTurns user turns at the tail stay verbatim. ok is false when there is
// nothing before the kept turns to summarize.
func (a *App) compactableSpan(keepTurns int) (start, end int, ok bool) {
	// turn starts: indices of user messages (ignoring leading system notes)
	var turnStarts []int
	for i := range a.messages {
		switch a.messages[i].Role {
		case "system":
			continue
		case "user":
			turnStarts = append(turnStarts, i)
		}
	}
	if len(turnStarts) <= keepTurns {
		return 0, 0, false
	}
	start = 0
	for start < len(a.messages) && a.messages[start].Role == "system" {
		start++
	}
	if keepTurns == 0 {
		// everything up to the end of the transcript is replaceable
		end = len(a.messages)
	} else {
		end = turnStarts[len(turnStarts)-keepTurns]
	}
	if start >= end {
		return 0, 0, false
	}
	return start, end, true
}

// compactRequestMessages builds the API payload for the summarization pass:
// system prompt(s), the messages of the span being compacted, and the fixed
// instruction.
func (a *App) compactRequestMessages(start, end int) []ollama.Message {
	apiMsgs := make([]ollama.Message, 0, end-start+1)
	if a.systemPrompt != "" {
		apiMsgs = append(apiMsgs, ollama.Message{Role: "system", Content: a.systemPrompt})
	}
	if a.agentMode {
		apiMsgs = append(apiMsgs, ollama.Message{Role: "system", Content: a.agentPrompt()})
	}
	apiMsgs = append(apiMsgs, a.activeSkillMessages()...)
	for _, m := range a.messages[start:end] {
		switch m.Role {
		case "search":
			apiMsgs = append(apiMsgs, ollama.Message{Role: "user", Content: searchContext(m)})
		default:
			msg := ollama.Message{
				Role:    m.Role,
				Content: m.Content + attachmentContext(m),
			}
			if m.Role == "tool" {
				// tool rows outside a round confuse the API; present them as
				// plain notes for summarization
				msg.Role = "user"
				msg.Content = "Tool result (" + m.Name + "): " + m.Content
			}
			apiMsgs = append(apiMsgs, msg)
		}
	}
	apiMsgs = append(apiMsgs, ollama.Message{Role: "user", Content: compactInstruction})
	return apiMsgs
}

// beginCompact records what will be replaced and starts the summarization
// stream. On streamTickMsg{done} with compacting set, finishCompact swaps the
// span for the summary bubble.
func (a *App) beginCompact(keepTurns int) error {
	start, end, ok := a.compactableSpan(keepTurns)
	if !ok {
		return fmt.Errorf("nothing to compact — no completed turns before the last %d", keepTurns)
	}
	a.compactStart = start
	a.compactEnd = end
	a.messages = append(a.messages, ChatMessage{
		Role:    "system",
		Content: fmt.Sprintf("Compacting %d…%d — summarizing the earlier conversation.", start, end),
		Time:    time.Now(),
	})
	return nil
}

// finishCompact replaces the compacted span with one assistant-role message
// carrying the summary. The on-screen transcript collapses to the
// [compact context] bubble plus the kept turns.
func (a *App) finishCompact(summary string) {
	summary = strings.TrimSpace(summary)
	if summary == "" {
		summary = "(the model returned an empty summary)"
	}
	msg := ChatMessage{
		Role:    "assistant",
		Content: compactPrefix + " " + summary,
		Time:    time.Now(),
	}
	a.messages = append(a.messages[:a.compactStart], append([]ChatMessage{msg}, a.messages[a.compactEnd:]...)...)
}

// cmdCompact implements /compact [n|--off|--on|--status]. Bare /compact
// summarizes everything; /compact <n> keeps the last n user turns verbatim.
func (a *App) cmdCompact(args []string) tea.Cmd {
	a.input.SetValue("")

	arg := ""
	if len(args) > 0 {
		arg = strings.ToLower(strings.TrimSpace(args[0]))
	}

	switch arg {
	case "--off", "off":
		a.autoCompact = false
		a.persistConfig()
		a.addSystemMessage("Auto-compact disabled — run /compact manually.")
		return tea.Batch()
	case "--on", "on":
		a.autoCompact = true
		a.persistConfig()
		a.addSystemMessage("Auto-compact enabled — the transcript is summarized automatically past ~24k estimated tokens. /compact --off disables it.")
		return tea.Batch()
	case "--status", "status":
		est := a.estimateTokens()
		_, _, ok := a.compactableSpan(0)
		state := "nothing to compact"
		if ok {
			state = "would summarize the transcript"
		}
		auto := "off"
		if a.autoCompact {
			auto = "on"
		}
		a.addSystemMessage(fmt.Sprintf("Context estimate: ~%d tokens (threshold %d) · auto-compact: %s · %s.", est, autoCompactTokenThreshold, auto, state))
		return tea.Batch()
	}

	// /compact <n> — the argument keeps the last n user turns verbatim.
	keepTurns := 0
	if arg != "" {
		n, err := atoiStrict(arg)
		if err != nil || n < 0 {
			a.addSystemMessage("⚠ " + arg + " is not a turn count — " + compactUsage)
			return tea.Batch()
		}
		keepTurns = n
	}

	if a.streaming || a.summarizing {
		a.addSystemMessage("⚠ Wait for the current reply to finish before compacting.")
		return tea.Batch()
	}

	// Preview first: show what would be replaced and wait for y/n/esc so a
	// /compact typo can't silently fold the conversation away.
	start, end, ok := a.compactableSpan(keepTurns)
	if !ok {
		a.addSystemMessage(fmt.Sprintf("⚠ nothing to compact — no completed turns before the last %d.", keepTurns))
		return tea.Batch()
	}
	a.compactArmed = true
	a.compactKeepTurns = keepTurns
	span := a.estimateSpanTokens(start, end)
	kept := "everything"
	if keepTurns > 0 {
		kept = fmt.Sprintf("the last %d turns", keepTurns)
	}
	a.addSystemMessage(fmt.Sprintf("Compact messages %d–%d (~%s est. tokens) into one [compact context] block; %s stays verbatim. y to compact · n/esc to cancel.",
		start+1, end, formatTokCount(int64(span)), kept))
	return tea.Batch()
}

// runCompact executes an armed /compact: records the span, starts the
// summarization stream and swaps the span for the summary when it lands.
func (a *App) runCompact() tea.Cmd {
	keep := a.compactKeepTurns
	a.compactArmed = false
	if err := a.beginCompact(keep); err != nil {
		a.addSystemMessage("⚠ " + err.Error())
		return tea.Batch()
	}
	start, end := a.compactStart, a.compactEnd
	apiMessages := a.compactRequestMessages(start, end)
	a.compacting = true
	a.showWelcome = false
	a.refreshChatView()
	return a.startStream(apiMessages)
}

// maybeAutoCompact runs before sending a new prompt: once the rough estimate
// passes the threshold it compacts everything but the last two turns instead
// of growing the payload further.
func (a *App) maybeAutoCompact() tea.Cmd {
	if !a.autoCompact || a.streaming || a.summarizing || a.compacting {
		return nil
	}
	if a.estimateTokens() < autoCompactTokenThreshold {
		return nil
	}
	start, end, ok := a.compactableSpan(2)
	if !ok {
		return nil
	}
	a.compactStart, a.compactEnd = start, end
	a.messages = append(a.messages, ChatMessage{
		Role:    "system",
		Content: fmt.Sprintf("Auto-compact: summarizing %d…%d (context estimate passed %d tokens).", start, end, autoCompactTokenThreshold),
		Time:    time.Now(),
	})
	apiMessages := a.compactRequestMessages(start, end)
	a.compacting = true
	// the compact happens between the user message and its reply — once
	// the summary lands, the original send resumes
	a.resumeAfterCompact = true
	a.refreshChatView()
	return a.startStream(apiMessages)
}

// atoiStrict parses a non-negative integer, rejecting signs and spaces.
func atoiStrict(s string) (int, error) {
	if s == "" {
		return 0, fmt.Errorf("empty")
	}
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("not a number")
		}
		n = n*10 + int(r-'0')
		if n > 1_000_000 {
			return 0, fmt.Errorf("too large")
		}
	}
	return n, nil
}
