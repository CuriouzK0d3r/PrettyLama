package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/CuriouzK0d3r/PrettyLama/storage"

	tea "github.com/charmbracelet/bubbletea"
)

// /export [name] writes the whole transcript — bubbles, tool runs, search
// blocks and attachment lists — to ~/.prettylama/saves/<name>.md.

const exportUsage = "Usage: /export [name] — saves the whole conversation to ~/.prettylama/saves/<name>.md (default name: chat-<timestamp>)."

// cmdExport builds the transcript and writes it in the background; the
// result lands as a system note via transcriptSavedMsg.
func (a *App) cmdExport(args []string) tea.Cmd {
	a.input.SetValue("")
	if a.streaming || a.searching {
		a.addSystemMessage("⚠ Wait for the current reply to finish before exporting.")
		return tea.Batch()
	}
	if len(a.messages) == 0 {
		a.addSystemMessage("⚠ Nothing to export — the chat is empty.")
		return tea.Batch()
	}
	name := strings.Join(args, " ")
	doc := a.buildTranscriptMarkdown()
	return func() tea.Msg {
		path, err := storage.SaveTranscriptMarkdown(name, doc)
		return transcriptSavedMsg{path: path, err: err}
	}
}

// buildTranscriptMarkdown renders the on-screen transcript as Markdown:
// user/assistant turns as headed sections, tool runs as fenced blocks,
// search blocks with linked results, system notes as quotes, and
// attachments listed under their message.
func (a *App) buildTranscriptMarkdown() string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "# PrettyLama chat\n\n- model: %s\n- exported: %s\n- messages: %d\n\n---\n\n",
		a.chatModel, time.Now().Format("2006-01-02 15:04"), len(a.messages))

	for _, m := range a.messages {
		switch m.Role {
		case "system":
			fmt.Fprintf(&sb, "> ◇ %s\n\n", m.Content)
			continue
		case "search":
			fmt.Fprintf(&sb, "## 🔍 web search — %s (%d results)\n\n", m.Content, len(m.Results))
			for _, r := range m.Results {
				fmt.Fprintf(&sb, "- [%s](%s)\n", r.Title, r.URL)
			}
			sb.WriteString("\n")
		case "tool":
			fmt.Fprintf(&sb, "**tool %s** →\n\n```\n%s\n```\n\n", m.Name, m.Content)
		case "user":
			sb.WriteString("## 🧑 user\n\n" + m.Content + "\n\n")
		default: // assistant
			sb.WriteString("## 🤖 " + a.chatModel + "\n\n")
			if m.Thinking != "" {
				sb.WriteString("> thinking: " + m.Thinking + "\n\n")
			}
			sb.WriteString(m.Content + "\n\n")
		}

		if len(m.Attachments) > 0 {
			for _, att := range m.Attachments {
				fmt.Fprintf(&sb, "%s %s · %s\n", attachmentIcon(att), att.Name, humanSize(att.Size))
			}
			sb.WriteString("\n")
		}
	}
	return sb.String()
}
