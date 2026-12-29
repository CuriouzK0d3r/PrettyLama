package ui

import (
	"github.com/charmbracelet/lipgloss"
)

// renderHelpBody renders the help reference as the body of a centered modal
// (see renderChat). Rows render at the modal's content width; on tall
// terminals the two sections sit side by side, otherwise they stack and the
// modal scrolls (↑↓/pgup/pgdn).
func (a *App) renderHelpBody(t Theme) string {
	w, _ := a.modalSize()

	cmdRows := [][2]string{
		{"/model [name]", "switch model"},
		{"/theme [name]", "switch theme"},
		{"/system [msg]", "set system prompt"},
		{"/search [-n N] [-s] query", "web search, -s summarizes"},
		{"/file [path]", "attach text, pdf or image"},
		{"/detach [n·name·all]", "remove attached files"},
		{"/remote [host]", "switch ollama server"},
		{"/clear · /new", "new chat"},
		{"/models", "open picker"},
		{"/pull <model>", "download a model (esc cancels)"},
		{"/delete <model>", "remove a local model"},
		{"/show [model]", "model details"},
		{"/ps", "models loaded in memory (RAM/VRAM)"},
		{"/version", "PrettyLama and ollama server versions"},
		{"/usage [reset]", "session token totals"},
		{"/sessions · /history", "saved sessions (search: /, pin: p)"},
		{"/save [title]", "save session with a title"},
		{"/export [name]", "save the whole chat as .md"},
		{"/paste", "attach the clipboard image"},
		{"/apikey [key·clear]", "save/clear the web-search key"},
		{"ctrl+f", "search the chat transcript"},
		{"/copy", "copy last reply"},
		{"/select", "toggle text selection"},
		{"/plan [on·off·save]", "plan mode: todo_write plan mirrored to .md"},
		{"/ctx <n> · keep <min>", "context window · model keep-alive"},
		{"/temp · /top-p · /top-k …", "sampling params (reset to unset)"},
		{"/compact [n|status]", "preview then summarize the transcript"},
		{"/edit", "edit the last message"},
		{"/agent [on·off]", "coding-agent mode (todo_write, fetch_url, approvals)"},
		{"/agent undo [all]·rounds·timeout·policy", "revert write(s) · round cap · command cap · approval gate"},
		{"/mcp [reload·tools]", "MCP servers: status · reconnect · tool names"},
		{"/skill · /skills", "load a skill's instructions into the session"},
		{"/help", "toggle help"},
		{"/quit · /exit", "quit"},
	}
	keyRows := [][2]string{
		{"enter", "send message (queues while streaming)"},
		{"shift+enter", "new line in composer"},
		{"tab", "autocomplete /"},
		{"ctrl+p", "command palette"},
		{"ctrl+a", "toggle agent mode"},
		{"ctrl+l", "toggle plan mode"},
		{"ctrl+r", "regenerate reply"},
		{"@ + tab/enter", "attach file (fuzzy, cwd subtree)"},
		{"ctrl+y", "copy last reply"},
		{"ctrl+g", "toggle text selection"},
		{"ctrl+alt+v", "paste clipboard image"},
		{"ctrl+↑↓", "prompt history"},
		{"esc", "stop generating / close this panel"},
		{"y/n/a/A/esc", "approve · deny · always tool · auto-approve all · abort"},
		{"ctrl+n", "new chat"},
		{"ctrl+e", "edit last message"},
		{"ctrl+j", "switch model (opens picker)"},
		{"ctrl+t", "cycle theme"},
		{"ctrl+s", "save session"},
		{"ctrl+u", "clear input"},
		{"ctrl+x", "remove attachment"},
		{"↑↓ · wheel", "scroll chat"},
		{"click save", "export that reply as .md"},
		{"ctrl+h", "close help"},
		{"ctrl+c", "quit"},
	}

	cmdCol := lipgloss.NewStyle().Foreground(t.Subtle).Bold(true).Render("SLASH COMMANDS") + "\n"
	for _, r := range cmdRows {
		cmd := lipgloss.NewStyle().Foreground(t.Accent).Width(30).Render(r[0])
		desc := lipgloss.NewStyle().Foreground(t.Subtle).Render(r[1])
		cmdCol += lipgloss.JoinHorizontal(lipgloss.Bottom, cmd, desc) + "\n"
	}

	keyCol := lipgloss.NewStyle().Foreground(t.Subtle).Bold(true).Render("KEYS") + "\n"
	for _, r := range keyRows {
		chip := lipgloss.NewStyle().Width(19).Render(keycap(t, r[0]))
		desc := lipgloss.NewStyle().Foreground(t.Subtle).Render(r[1])
		keyCol += lipgloss.JoinHorizontal(lipgloss.Bottom, chip, desc) + "\n"
	}

	var cols string
	if w >= 110 {
		cols = lipgloss.JoinHorizontal(lipgloss.Top, cmdCol, "    ", keyCol)
	} else {
		cols = lipgloss.JoinVertical(lipgloss.Left, cmdCol, "", keyCol)
	}

	footer := lipgloss.NewStyle().Foreground(t.Subtle).
		Render("esc / ctrl+h close · ↑↓/pgup/pgdn scroll")
	return lipgloss.JoinVertical(lipgloss.Left, cols, "", footer)
}
