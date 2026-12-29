package ui

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"

	"github.com/CuriouzK0d3r/PrettyLama/mcp"
	"github.com/CuriouzK0d3r/PrettyLama/ollama"
)

// fakeMCPConn is an in-memory mcpConnection for the UI tests.
type fakeMCPConn struct {
	tools   []mcp.Tool
	res     mcp.CallResult
	err     error
	gotName string
	gotArgs map[string]any
	closed  bool
}

func (f *fakeMCPConn) ListTools(ctx context.Context) ([]mcp.Tool, error) {
	return f.tools, nil
}

func (f *fakeMCPConn) CallTool(ctx context.Context, name string, args map[string]any) (mcp.CallResult, error) {
	f.gotName, f.gotArgs = name, args
	return f.res, f.err
}

func (f *fakeMCPConn) Close() error {
	f.closed = true
	return nil
}

// withFakeMCP wires one connected server and its tool index into the app.
func withFakeMCP(a *App, server string, conn *fakeMCPConn, tools ...mcp.Tool) {
	a.mcpConnected = true
	a.mcpClients = map[string]mcpConnection{server: conn}
	a.mcpToolIndex = map[string]mcpToolRef{}
	a.mcpTools = nil
	a.mcpStatus = map[string]string{server: "connected"}
	conn.tools = tools
	for _, tool := range tools {
		name := mcpToolName(server, tool.Name, a.mcpToolIndex)
		a.mcpTools = append(a.mcpTools, ollama.Tool{
			Type: "function",
			Function: ollama.ToolFunction{
				Name:        name,
				Description: tool.Description,
				Parameters:  tool.InputSchema,
			},
		})
		a.mcpToolIndex[name] = mcpToolRef{Server: server, Tool: tool.Name}
	}
}

func TestMCPToolNameSanitizes(t *testing.T) {
	name := mcpToolName("my server!", "read/notes.v2", map[string]mcpToolRef{})
	if !strings.HasPrefix(name, "mcp_my_server__read_notes_v2") {
		t.Errorf("name = %q, want sanitized mcp_ prefix", name)
	}
	if len(name) > 64 {
		t.Errorf("name too long: %d chars", len(name))
	}

	long := mcpToolName(strings.Repeat("s", 80), strings.Repeat("t", 80), map[string]mcpToolRef{})
	if len(long) > 64 {
		t.Errorf("long name = %d chars, want <= 64", len(long))
	}
}

func TestMCPToolNameCollision(t *testing.T) {
	taken := map[string]mcpToolRef{}
	first := mcpToolName("a b", "x/y", taken)
	taken[first] = mcpToolRef{Server: "a b", Tool: "x/y"}
	second := mcpToolName("a_b", "x_y", taken)
	if first == second {
		t.Fatalf("collision not resolved: both %q", first)
	}
	if !strings.HasSuffix(second, "_2") {
		t.Errorf("second name = %q, want a _2 suffix", second)
	}
}

func TestAgentToolsetGating(t *testing.T) {
	a := newTestApp(t)
	withFakeMCP(a, "notes", &fakeMCPConn{}, mcp.Tool{Name: "read", Description: "Read a note"})

	a.agentMode = false
	if got := a.agentToolset(); got != nil {
		t.Errorf("non-agent toolset = %d tools, want nil", len(got))
	}

	a.agentMode = true
	got := a.agentToolset()
	if len(got) != len(agentTools)+1 {
		t.Errorf("agent toolset = %d tools, want %d", len(got), len(agentTools)+1)
	}
	if got[len(got)-1].Function.Name != "mcp_notes_read" {
		t.Errorf("last tool = %q, want mcp_notes_read", got[len(got)-1].Function.Name)
	}
}

func TestIsMutatingToolMCP(t *testing.T) {
	a := newTestApp(t)
	withFakeMCP(a, "notes", &fakeMCPConn{}, mcp.Tool{Name: "read"})

	if !a.isMutatingTool("mcp_notes_read") {
		t.Error("MCP tools must pass the approval gate")
	}
	if a.isMutatingTool("read_file") {
		t.Error("built-in read-only tools must not need approval")
	}
	if !a.isMutatingTool("write_file") {
		t.Error("built-in write_file must need approval")
	}
}

func TestRunToolRoutesToMCP(t *testing.T) {
	a := newTestApp(t)
	conn := &fakeMCPConn{res: mcp.CallResult{Content: []mcp.ContentBlock{
		{Type: "text", Text: "note 42 body"},
	}}}
	withFakeMCP(a, "notes", conn, mcp.Tool{Name: "read"})

	out := a.runTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name:      "mcp_notes_read",
		Arguments: map[string]any{"id": "42"},
	}})
	if out.IsErr {
		t.Fatalf("unexpected error result: %s", out.Output)
	}
	if !strings.Contains(out.Output, "note 42 body") {
		t.Errorf("output = %q", out.Output)
	}
	if conn.gotName != "read" {
		t.Errorf("remote tool = %q, want read", conn.gotName)
	}
	if conn.gotArgs["id"] != "42" {
		t.Errorf("remote args = %v", conn.gotArgs)
	}
}

func TestRunMCPToolIsError(t *testing.T) {
	a := newTestApp(t)
	conn := &fakeMCPConn{res: mcp.CallResult{
		Content: []mcp.ContentBlock{{Type: "text", Text: "remote failure"}},
		IsError: true,
	}}
	withFakeMCP(a, "notes", conn, mcp.Tool{Name: "read"})

	out := a.runTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name:      "mcp_notes_read",
		Arguments: map[string]any{},
	}})
	if !out.IsErr || !strings.Contains(out.Output, "remote failure") {
		t.Errorf("result = %+v", out)
	}
}

func TestRunMCPToolTransportError(t *testing.T) {
	a := newTestApp(t)
	conn := &fakeMCPConn{err: errors.New("connection reset")}
	withFakeMCP(a, "notes", conn, mcp.Tool{Name: "read"})

	out := a.runTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name: "mcp_notes_read",
	}})
	if !out.IsErr || !strings.Contains(out.Output, "connection reset") {
		t.Errorf("result = %+v", out)
	}
}

func TestRunMCPToolNotConnected(t *testing.T) {
	a := newTestApp(t)
	a.mcpToolIndex = map[string]mcpToolRef{"mcp_x_y": {Server: "x", Tool: "y"}}
	a.mcpClients = map[string]mcpConnection{}

	out := a.runTool(ollama.ToolCall{Function: ollama.ToolCallFunction{Name: "mcp_x_y"}})
	if !out.IsErr || !strings.Contains(out.Output, "not connected") {
		t.Errorf("result = %+v", out)
	}
}

func TestFormatMCPResult(t *testing.T) {
	res := mcp.CallResult{Content: []mcp.ContentBlock{
		{Type: "text", Text: "first"},
		{Type: "text", Text: "second"},
		{Type: "image"}, // non-text: JSON-encoded, not dropped
	}}
	out := formatMCPResult(res)
	for _, want := range []string{"first", "second", `"type":"image"`} {
		if !strings.Contains(out, want) {
			t.Errorf("output %q missing %q", out, want)
		}
	}

	if got := formatMCPResult(mcp.CallResult{}); got != "(no output)" {
		t.Errorf("empty result = %q", got)
	}

	big := formatMCPResult(mcp.CallResult{Content: []mcp.ContentBlock{
		{Type: "text", Text: strings.Repeat("x", agentReadLimit+100)},
	}})
	if len(big) > agentReadLimit+100 {
		t.Errorf("big output not truncated: %d bytes", len(big))
	}
}

func TestCmdMCPNoServers(t *testing.T) {
	a := newTestApp(t)

	a.input.SetValue("/mcp")
	a.SlashCommand()

	if len(a.messages) == 0 {
		t.Fatal("expected a system message")
	}
	last := a.messages[len(a.messages)-1].Content
	if !strings.Contains(last, "mcp_servers") {
		t.Errorf("message = %q, want a config example", last)
	}
}

func TestCmdMCPSummary(t *testing.T) {
	a := newTestApp(t)
	a.cfg.MCPServers = map[string]mcp.ServerConfig{
		"notes": {Command: "npx", Args: []string{"-y", "server-notes"}},
		"web":   {Command: "uvx", Args: []string{"server-web"}},
	}
	a.mcpStatus = map[string]string{"notes": "connected · 2 tools"}

	a.input.SetValue("/mcp")
	a.SlashCommand()

	last := ""
	for _, msg := range a.messages {
		if msg.Role == "system" {
			last = msg.Content
		}
	}
	if !strings.Contains(last, "notes") || !strings.Contains(last, "web") {
		t.Errorf("summary = %q, want both servers", last)
	}
	if !strings.Contains(last, "connected · 2 tools") {
		t.Errorf("summary missing status: %q", last)
	}
}

func TestCmdMCPTools(t *testing.T) {
	a := newTestApp(t)
	withFakeMCP(a, "notes", &fakeMCPConn{}, mcp.Tool{Name: "read", Description: "Read a note"})

	a.input.SetValue("/mcp tools")
	a.SlashCommand()

	last := ""
	for _, msg := range a.messages {
		if msg.Role == "system" {
			last = msg.Content
		}
	}
	if !strings.Contains(last, "mcp_notes_read") || !strings.Contains(last, "notes/read") {
		t.Errorf("tools list = %q", last)
	}
}

func TestApplyMCPConnect(t *testing.T) {
	a := newTestApp(t)
	conn := &fakeMCPConn{}
	msg := mcpReadyMsg{
		clients: map[string]mcpConnection{"notes": conn},
		status:  map[string]string{"notes": "connected · 1 tool"},
		errs:    map[string]string{},
		tools:   []ollama.Tool{{Type: "function", Function: ollama.ToolFunction{Name: "mcp_notes_read"}}},
		index:   map[string]mcpToolRef{"mcp_notes_read": {Server: "notes", Tool: "read"}},
		report:  true,
	}

	a.applyMCPConnect(msg)

	if !a.mcpConnected || a.mcpConnecting {
		t.Errorf("connected = %v connecting = %v", a.mcpConnected, a.mcpConnecting)
	}
	if len(a.mcpTools) != 1 || len(a.mcpToolIndex) != 1 {
		t.Errorf("tools = %d index = %d", len(a.mcpTools), len(a.mcpToolIndex))
	}
	if len(a.messages) == 0 || !strings.Contains(a.messages[len(a.messages)-1].Content, "MCP connected") {
		t.Errorf("expected a connection notice, messages = %+v", a.messages)
	}
}

func TestApplyMCPConnectQuietOnAuto(t *testing.T) {
	a := newTestApp(t)
	before := len(a.messages)
	a.applyMCPConnect(mcpReadyMsg{
		clients: map[string]mcpConnection{},
		status:  map[string]string{},
		errs:    map[string]string{},
	})
	if len(a.messages) != before {
		t.Errorf("auto-connect should stay quiet on success, got %d new messages", len(a.messages)-before)
	}
}

func TestApplyMCPConnectReportsErrors(t *testing.T) {
	a := newTestApp(t)
	a.applyMCPConnect(mcpReadyMsg{
		clients: map[string]mcpConnection{},
		status:  map[string]string{"notes": "failed: no command configured"},
		errs:    map[string]string{"notes": "no command configured"},
	})
	last := a.messages[len(a.messages)-1].Content
	if !strings.Contains(last, "no command configured") {
		t.Errorf("error notice = %q", last)
	}
}

func TestCloseMCP(t *testing.T) {
	a := newTestApp(t)
	conn := &fakeMCPConn{}
	withFakeMCP(a, "notes", conn, mcp.Tool{Name: "read"})

	a.closeMCP()
	if !conn.closed {
		t.Error("Close was not called on the connection")
	}
	if a.mcpConnected || a.mcpClients != nil || a.mcpTools != nil || a.mcpToolIndex != nil {
		t.Error("state not cleared")
	}
}

func TestMCPApprovalDetail(t *testing.T) {
	tc := ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name:      "mcp_notes_read",
		Arguments: map[string]any{"id": "42"},
	}}
	detail := mcpApprovalDetail(mcpToolRef{Server: "notes", Tool: "read"}, tc)
	if !strings.Contains(detail, "mcp notes · read") {
		t.Errorf("detail = %q, want the server/tool banner", detail)
	}
	if !strings.Contains(detail, `"id": "42"`) {
		t.Errorf("detail = %q, want pretty-printed args", detail)
	}
}

func TestMCPToolNameStable(t *testing.T) {
	// repeated builds produce identical names (sessionAllowed relies on it)
	index := map[string]mcpToolRef{}
	first := mcpToolName("notes", "read", index)
	index[first] = mcpToolRef{Server: "notes", Tool: "read"}
	second := mcpToolName("notes", "read", map[string]mcpToolRef{})
	if first != second {
		t.Errorf("names differ across builds: %q vs %q", first, second)
	}
}

func TestAgentModeOnKicksOffMCPConnect(t *testing.T) {
	a := newTestApp(t)
	a.cfg.MCPServers = map[string]mcp.ServerConfig{"notes": {Command: "true"}}

	if a.mcpConnecting {
		t.Fatal("nothing should be connecting before agent mode")
	}
	a.cmdAgent(nil) // flip agent mode on
	if !a.agentMode {
		t.Fatal("agent mode should be on")
	}
	if !a.mcpConnecting {
		t.Error("enabling agent mode should start connecting MCP servers")
	}
}

func TestMCPMaybeConnectSkips(t *testing.T) {
	a := newTestApp(t)
	a.cfg.MCPServers = map[string]mcp.ServerConfig{"notes": {Command: "true"}}

	a.agentMode = false
	if cmd := a.mcpMaybeConnect(); cmd != nil {
		t.Error("no connection without agent mode")
	}

	a.agentMode = true
	a.mcpConnected = true
	if cmd := a.mcpMaybeConnect(); cmd != nil {
		t.Error("no reconnection once connected")
	}

	a.mcpConnected = false
	a.mcpConnecting = true
	if cmd := a.mcpMaybeConnect(); cmd != nil {
		t.Error("no second connection while one is in flight")
	}

	a.mcpConnecting = false
	if cmd := a.mcpMaybeConnect(); cmd == nil {
		t.Error("expected a connection command")
	}
}

func TestCmdMCPReloadWhileConnecting(t *testing.T) {
	a := newTestApp(t)
	a.cfg.MCPServers = map[string]mcp.ServerConfig{"notes": {Command: "true"}}
	a.mcpConnecting = true

	before := len(a.messages)
	a.input.SetValue("/mcp reload")
	a.SlashCommand()

	if len(a.messages) != before+1 {
		t.Fatalf("expected one notice, got %d new messages", len(a.messages)-before)
	}
	if !strings.Contains(a.messages[len(a.messages)-1].Content, "already connecting") {
		t.Errorf("message = %q", a.messages[len(a.messages)-1].Content)
	}
}

// TestConnectMCPRealServer exercises the whole spawn path against a tiny
// shell-script MCP server: handshake, tools/list, tools/call and Close.
func TestConnectMCPRealServer(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake server is a sh script")
	}

	script := `
while IFS= read -r line; do
  case "$line" in
    *'"method":"initialize"'*)
      printf '%s\n' '{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2024-11-05","capabilities":{"tools":{}},"serverInfo":{"name":"fake","version":"1.0"}}}';;
    *'"method":"tools/list"'*)
      printf '%s\n' '{"jsonrpc":"2.0","id":2,"result":{"tools":[{"name":"echo","description":"Echo text","inputSchema":{"type":"object","properties":{"text":{"type":"string"}}}}]}}';;
    *'"method":"tools/call"'*)
      printf '%s\n' '{"jsonrpc":"2.0","id":3,"result":{"content":[{"type":"text","text":"pong"}]}}';;
  esac
done
`

	a := newTestApp(t)
	a.cfg.MCPServers = map[string]mcp.ServerConfig{
		"fake": {Command: "sh", Args: []string{"-c", script}},
	}

	msg, ok := a.connectMCP(true)().(mcpReadyMsg)
	if !ok {
		t.Fatal("connectMCP did not return an mcpReadyMsg")
	}
	if len(msg.errs) != 0 {
		t.Fatalf("connect errors: %v", msg.errs)
	}
	if len(msg.tools) != 1 {
		t.Fatalf("got %d tools, want 1", len(msg.tools))
	}
	if msg.tools[0].Function.Name != "mcp_fake_echo" {
		t.Errorf("tool name = %q", msg.tools[0].Function.Name)
	}
	if msg.tools[0].Function.Description != "Echo text" {
		t.Errorf("description = %q", msg.tools[0].Function.Description)
	}

	// apply the connection, then call through the app's routing
	a.applyMCPConnect(msg)
	out := a.runTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name:      "mcp_fake_echo",
		Arguments: map[string]any{"text": "hi"},
	}})
	if out.IsErr || !strings.Contains(out.Output, "pong") {
		t.Errorf("tool result = %+v", out)
	}

	a.closeMCP()
}
