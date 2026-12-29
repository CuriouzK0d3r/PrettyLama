// Package mcp is a minimal Model Context Protocol client over stdio. It
// spawns a configured server, performs the initialize handshake, and exposes
// its tools to PrettyLama's agent.
package mcp

// ProtocolVersion is the MCP revision this client speaks.
const ProtocolVersion = "2024-11-05"

// ServerConfig describes one MCP server to launch. It lives in
// ~/.prettylama/config.json under "mcp_servers".
type ServerConfig struct {
	Command string            `json:"command"`        // executable to spawn
	Args    []string          `json:"args,omitempty"` // arguments
	Env     map[string]string `json:"env,omitempty"`  // extra environment variables
	Dir     string            `json:"dir,omitempty"`  // working directory (default: inherited)
}

// Tool is one tool advertised by an MCP server (tools/list).
type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// ContentBlock is one piece of a tool result. PrettyLama renders text blocks
// and JSON-encodes any other kind so nothing is silently dropped.
type ContentBlock struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

// CallResult is the tools/call response payload.
type CallResult struct {
	Content []ContentBlock `json:"content"`
	IsError bool           `json:"isError"`
}
