package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/CuriouzK0d3r/PrettyLama/mcp"
	"github.com/CuriouzK0d3r/PrettyLama/ollama"

	tea "github.com/charmbracelet/bubbletea"
)

// MCP (Model Context Protocol) servers extend the agent with remote tools.
// Servers are configured in ~/.prettylama/config.json and connected lazily
// when agent mode turns on (or explicitly with /mcp reload); every remote
// tool is exposed to the model under an "mcp_<server>_<tool>" name and —
// because the client cannot know whether a remote tool mutates anything —
// all of them pass through the approval gate.

// mcpConnection is the subset of *mcp.Client the UI uses; an interface so
// tests can inject a fake server.
type mcpConnection interface {
	ListTools(ctx context.Context) ([]mcp.Tool, error)
	CallTool(ctx context.Context, name string, args map[string]any) (mcp.CallResult, error)
	Close() error
}

// mcpToolRef maps a model-facing tool name back to its server and the tool
// name that server knows.
type mcpToolRef struct {
	Server string
	Tool   string
}

// mcpReadyMsg lands the result of connecting every configured server
// (produced by connectMCP, consumed in update.go).
type mcpReadyMsg struct {
	clients map[string]mcpConnection
	tools   []ollama.Tool
	index   map[string]mcpToolRef
	status  map[string]string // server name -> human status line
	errs    map[string]string // server name -> failure detail
	report  bool              // explicit /mcp reload: announce the result
}

// mcpToolName builds the model-facing name for one remote tool: an
// "mcp_" prefix, sanitized server and tool, capped at Ollama's 64-char
// limit, with a numeric suffix when two names collide after sanitizing.
func mcpToolName(server, tool string, taken map[string]mcpToolRef) string {
	base := "mcp_" + sanitizeMCPName(server) + "_" + sanitizeMCPName(tool)
	if len(base) > 60 {
		base = base[:60]
	}
	name := base
	for i := 2; ; i++ {
		if _, exists := taken[name]; !exists {
			return name
		}
		suffix := fmt.Sprintf("_%d", i)
		cut := len(base)
		if cut+len(suffix) > 64 {
			cut = 64 - len(suffix)
		}
		name = base[:cut] + suffix
	}
}

// sanitizeMCPName keeps letters, digits, '_' and '-' (Ollama's tool-name
// alphabet) and folds everything else to '_'.
func sanitizeMCPName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	if b.Len() == 0 {
		return "unnamed"
	}
	return b.String()
}

// agentToolset is the full tool list for an agent request: built-ins plus
// whatever MCP servers are connected. Nil outside agent mode.
func (a *App) agentToolset() []ollama.Tool {
	if !a.agentMode {
		return nil
	}
	if len(a.mcpTools) == 0 {
		return agentTools
	}
	out := make([]ollama.Tool, 0, len(agentTools)+len(a.mcpTools))
	out = append(out, agentTools...)
	out = append(out, a.mcpTools...)
	return out
}

// isMutatingTool reports whether a call must pass the approval gate.
// Built-in mutating tools do; every MCP tool does, since its side effects
// are unknowable from here.
func (a *App) isMutatingTool(name string) bool {
	if _, ok := a.mcpToolIndex[name]; ok {
		return true
	}
	return mutatingAgentTools[name]
}

// mcpMaybeConnect connects on demand (agent mode turned on, or restored from
// config at launch) unless there is nothing to do.
func (a *App) mcpMaybeConnect() tea.Cmd {
	if !a.agentMode || len(a.cfg.MCPServers) == 0 || a.mcpConnected || a.mcpConnecting {
		return nil
	}
	return a.connectMCP(false)
}

// connectMCP spawns every configured server and lists its tools in one
// background command; the Update loop applies the result.
func (a *App) connectMCP(report bool) tea.Cmd {
	servers := make(map[string]mcp.ServerConfig, len(a.cfg.MCPServers))
	for name, cfg := range a.cfg.MCPServers {
		servers[name] = cfg
	}
	if len(servers) == 0 {
		if report {
			a.addSystemMessage("No MCP servers configured — add \"mcp_servers\" to ~/.prettylama/config.json first.")
		}
		return nil
	}
	a.mcpConnecting = true

	return func() tea.Msg {
		names := make([]string, 0, len(servers))
		for name := range servers {
			names = append(names, name)
		}
		sort.Strings(names)

		msg := mcpReadyMsg{
			clients: map[string]mcpConnection{},
			index:   map[string]mcpToolRef{},
			status:  map[string]string{},
			errs:    map[string]string{},
			report:  report,
		}
		for _, name := range names {
			client, err := mcp.Start(context.Background(), name, servers[name])
			if err != nil {
				msg.errs[name] = err.Error()
				msg.status[name] = "failed: " + err.Error()
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), mcp.ListTimeout)
			tools, err := client.ListTools(ctx)
			cancel()
			if err != nil {
				_ = client.Close()
				msg.errs[name] = "tools/list: " + err.Error()
				msg.status[name] = "failed: " + err.Error()
				continue
			}
			msg.clients[name] = client
			msg.status[name] = fmt.Sprintf("connected · %s", plural(len(tools), "tool"))
			for _, tool := range tools {
				modelName := mcpToolName(name, tool.Name, msg.index)
				params := tool.InputSchema
				if params == nil {
					params = map[string]any{"type": "object", "properties": map[string]any{}}
				}
				desc := strings.TrimSpace(tool.Description)
				if desc == "" {
					desc = "MCP tool " + tool.Name + " from " + name
				}
				msg.tools = append(msg.tools, ollama.Tool{
					Type: "function",
					Function: ollama.ToolFunction{
						Name:        modelName,
						Description: desc,
						Parameters:  params,
					},
				})
				msg.index[modelName] = mcpToolRef{Server: name, Tool: tool.Name}
			}
		}
		return msg
	}
}

// applyMCPConnect folds a finished connection attempt into App state and,
// when the user asked for it (or something failed), reports the outcome.
func (a *App) applyMCPConnect(msg mcpReadyMsg) {
	a.mcpConnecting = false
	a.mcpConnected = true
	a.mcpClients = msg.clients
	a.mcpTools = msg.tools
	a.mcpToolIndex = msg.index
	a.mcpStatus = msg.status
	if msg.report || len(msg.errs) > 0 {
		a.addSystemMessage(formatMCPStatus(msg.status, msg.errs, len(msg.tools)))
	}
	a.refreshChatView()
}

// closeMCP stops every connected server (quit paths and /mcp reload).
func (a *App) closeMCP() {
	for name, client := range a.mcpClients {
		_ = client.Close()
		delete(a.mcpClients, name)
	}
	a.mcpClients = nil
	a.mcpTools = nil
	a.mcpToolIndex = nil
	a.mcpConnected = false
	a.mcpConnecting = false
}

// runMCPTool calls one remote tool and turns its content blocks into the
// transcript/model text.
func (a *App) runMCPTool(ref mcpToolRef, tc ollama.ToolCall) toolResult {
	client := a.mcpClients[ref.Server]
	if client == nil {
		return errResult("error: MCP server %q is not connected — run /mcp reload", ref.Server)
	}
	args, _ := tc.Function.Arguments.(map[string]any)
	ctx, cancel := context.WithTimeout(context.Background(), mcp.CallTimeout)
	defer cancel()
	res, err := client.CallTool(ctx, ref.Tool, args)
	if err != nil {
		return errResult("error: MCP %s/%s: %v", ref.Server, ref.Tool, err)
	}
	out := formatMCPResult(res)
	if res.IsError {
		return toolResult{Output: out, IsErr: true}
	}
	return okResult(out)
}

// formatMCPResult renders text blocks verbatim and encodes any other block
// kind as JSON so binary/resource blocks are still visible to the model.
func formatMCPResult(res mcp.CallResult) string {
	var parts []string
	for _, block := range res.Content {
		if block.Type == "text" || block.Text != "" {
			parts = append(parts, block.Text)
			continue
		}
		if b, err := json.Marshal(block); err == nil {
			parts = append(parts, string(b))
		}
	}
	out := strings.TrimSpace(strings.Join(parts, "\n"))
	if out == "" {
		out = "(no output)"
	}
	if len(out) > agentReadLimit {
		out = out[:agentReadLimit] + "\n…(tool output truncated)"
	}
	return out
}

// cmdMCP implements /mcp: bare lists configured servers and their state,
// "reload" reconnects, "tools" lists the model-facing tool names.
func (a *App) cmdMCP(args []string) tea.Cmd {
	a.input.SetValue("")
	if len(args) > 0 {
		switch strings.ToLower(args[0]) {
		case "reload":
			if a.mcpConnecting {
				a.addSystemMessage("MCP servers are already connecting — wait a moment.")
				return tea.Batch()
			}
			a.closeMCP()
			return a.connectMCP(true)
		case "tools":
			a.addSystemMessage(formatMCPTools(a.mcpTools, a.mcpToolIndex))
			return tea.Batch()
		}
	}
	a.addSystemMessage(formatMCPSummary(a.cfg.MCPServers, a.mcpStatus))
	return tea.Batch()
}

// formatMCPSummary renders the /mcp overview: configured servers, their
// connection state, and how to configure more.
func formatMCPSummary(servers map[string]mcp.ServerConfig, status map[string]string) string {
	if len(servers) == 0 {
		return "No MCP servers configured. Add them to ~/.prettylama/config.json and run /mcp reload:\n" +
			`"mcp_servers": {` + "\n" +
			`  "notes": {"command": "npx", "args": ["-y", "@modelcontextprotocol/server-everything"]}` + "\n" +
			`}` + "\n" +
			"MCP tools are available to the agent and ask for approval before running."
	}
	names := make([]string, 0, len(servers))
	for name := range servers {
		names = append(names, name)
	}
	sort.Strings(names)

	var sb strings.Builder
	fmt.Fprintf(&sb, "%s configured:", plural(len(names), "MCP server"))
	for _, name := range names {
		state := status[name]
		if state == "" {
			state = "not connected yet (connect by enabling agent mode or /mcp reload)"
		}
		fmt.Fprintf(&sb, "\n• %s — %s", name, state)
	}
	sb.WriteString("\n/mcp reload reconnects · /mcp tools lists the model-facing tool names")
	return sb.String()
}

// formatMCPTools lists the namespaced tools the model sees.
func formatMCPTools(tools []ollama.Tool, index map[string]mcpToolRef) string {
	if len(tools) == 0 {
		return "No MCP tools are connected — /mcp reload connects the configured servers."
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s exposed to the agent:", plural(len(tools), "MCP tool"))
	for _, tool := range tools {
		ref := index[tool.Function.Name]
		desc := strings.TrimSpace(tool.Function.Description)
		if len(desc) > 70 {
			desc = desc[:70] + "…"
		}
		fmt.Fprintf(&sb, "\n• %s ← %s/%s", tool.Function.Name, ref.Server, ref.Tool)
		if desc != "" {
			sb.WriteString(" — " + desc)
		}
	}
	return sb.String()
}

// formatMCPStatus reports a connection attempt: one ✓/⚠ line per server.
func formatMCPStatus(status, errs map[string]string, toolCount int) string {
	names := make([]string, 0, len(status))
	for name := range status {
		names = append(names, name)
	}
	sort.Strings(names)

	var sb strings.Builder
	if len(errs) == 0 {
		fmt.Fprintf(&sb, "✓ MCP connected — %s available to the agent.", plural(toolCount, "tool"))
	} else {
		sb.WriteString("⚠ MCP connection problems:")
	}
	for _, name := range names {
		if detail, failed := errs[name]; failed {
			fmt.Fprintf(&sb, "\n⚠ %s — %s", name, detail)
			continue
		}
		fmt.Fprintf(&sb, "\n• %s — %s", name, status[name])
	}
	sb.WriteString("\nMCP tools ask for approval before running · /mcp tools lists them · /mcp reload reconnects")
	return sb.String()
}

// mcpApprovalDetail renders the approval card body for a remote tool call:
// the server/tool banner plus pretty-printed arguments.
func mcpApprovalDetail(ref mcpToolRef, tc ollama.ToolCall) string {
	args, _ := tc.Function.Arguments.(map[string]any)
	pretty := "(no arguments)"
	if len(args) > 0 {
		if b, err := json.MarshalIndent(args, "", "  "); err == nil {
			pretty = string(b)
		}
	}
	return "mcp " + ref.Server + " · " + ref.Tool + "\n" + pretty
}
