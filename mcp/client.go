package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/CuriouzK0d3r/PrettyLama/version"
)

// Timeouts for the protocol phases. Tool calls are the slow path (a server
// may run a browser or a long query), so they get the most room.
var (
	InitTimeout = 30 * time.Second
	ListTimeout = 15 * time.Second
	CallTimeout = 60 * time.Second
)

// Client is one connected MCP server speaking JSON-RPC over stdio.
type Client struct {
	name    string
	in      io.ReadCloser  // server stdout
	out     io.WriteCloser // server stdin
	cmd     *exec.Cmd
	stderr  *tailBuffer
	cleanup func() // extra teardown for the process pipes

	nextID int64 // guarded by writeMu

	writeMu sync.Mutex
	closed  bool // guarded by writeMu

	pendingMu sync.Mutex
	pending   map[int64]chan rpcResponse

	readDone  chan struct{} // closed when the reader loop exits
	closeOnce sync.Once
	server    ServerInfo
}

// ServerInfo identifies the server from the initialize response.
type ServerInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// rpcRequest is an outgoing JSON-RPC message (id omitted for notifications).
type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      *int64 `json:"id,omitempty"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

// rpcMessage is any incoming message: request, notification or response.
// ID stays raw so server requests keep their original number-or-string shape.
type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type rpcResponse struct {
	Result json.RawMessage
	Error  *rpcError
}

// Start spawns the server process, wires its stdio to a Client and performs
// the initialize handshake. The context only bounds startup, not the
// lifetime of the server (Close ends it).
func Start(ctx context.Context, name string, cfg ServerConfig) (*Client, error) {
	if strings.TrimSpace(cfg.Command) == "" {
		return nil, fmt.Errorf("no command configured")
	}

	cmd := exec.Command(cfg.Command, cfg.Args...)
	if cfg.Dir != "" {
		cmd.Dir = cfg.Dir
	}
	env := os.Environ()
	for k, v := range cfg.Env {
		env = append(env, k+"="+v)
	}
	cmd.Env = env

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	tail := &tailBuffer{max: 4 * 1024}
	cmd.Stderr = tail

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", cfg.Command, err)
	}

	c := newClient(stdout, in)
	c.name = name
	c.cmd = cmd
	c.stderr = tail

	initCtx, cancel := context.WithTimeout(ctx, InitTimeout)
	defer cancel()
	if err := c.initialize(initCtx); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

// newClient wires a transport and starts the reader loop. Tests use this
// directly with in-memory pipes.
func newClient(in io.ReadCloser, out io.WriteCloser) *Client {
	c := &Client{
		in:       in,
		out:      out,
		pending:  map[int64]chan rpcResponse{},
		nextID:   1,
		readDone: make(chan struct{}),
	}
	go c.readLoop()
	return c
}

// Name is the configured server name.
func (c *Client) Name() string { return c.name }

// ServerInfo returns the name/version the server reported at initialize.
func (c *Client) ServerInfo() ServerInfo { return c.server }

// StderrTail returns the last few KB the server wrote to stderr (diagnostics
// for /mcp when a server misbehaves).
func (c *Client) StderrTail() string {
	if c.stderr == nil {
		return ""
	}
	return strings.TrimSpace(c.stderr.String())
}

// initialize performs the MCP handshake and the initialized notification.
func (c *Client) initialize(ctx context.Context) error {
	params := map[string]any{
		"protocolVersion": ProtocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo": map[string]any{
			"name":    "prettylama",
			"version": version.Version,
		},
	}
	raw, err := c.call(ctx, "initialize", params)
	if err != nil {
		return fmt.Errorf("initialize: %w", err)
	}
	var res struct {
		ProtocolVersion string     `json:"protocolVersion"`
		ServerInfo      ServerInfo `json:"serverInfo"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return fmt.Errorf("initialize: bad response: %w", err)
	}
	c.server = res.ServerInfo
	return c.notify("notifications/initialized", nil)
}

// ListTools fetches the server's tool catalog (single page; servers with
// pagination still return a first page).
func (c *Client) ListTools(ctx context.Context) ([]Tool, error) {
	raw, err := c.call(ctx, "tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	var res struct {
		Tools []Tool `json:"tools"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, fmt.Errorf("tools/list: bad response: %w", err)
	}
	return res.Tools, nil
}

// CallTool invokes one remote tool.
func (c *Client) CallTool(ctx context.Context, name string, args map[string]any) (CallResult, error) {
	if args == nil {
		args = map[string]any{}
	}
	raw, err := c.call(ctx, "tools/call", map[string]any{
		"name":      name,
		"arguments": args,
	})
	if err != nil {
		return CallResult{}, err
	}
	var res CallResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return CallResult{}, fmt.Errorf("tools/call: bad response: %w", err)
	}
	return res, nil
}

// call sends a request and waits for the matching response (or ctx end).
func (c *Client) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	ch := make(chan rpcResponse, 1)

	c.writeMu.Lock()
	if c.closed {
		c.writeMu.Unlock()
		return nil, fmt.Errorf("connection closed")
	}
	id := c.nextID
	c.nextID++
	c.pendingMu.Lock()
	c.pending[id] = ch
	c.pendingMu.Unlock()

	req := rpcRequest{JSONRPC: "2.0", ID: &id, Method: method, Params: params}
	err := c.write(req)
	c.writeMu.Unlock()
	if err != nil {
		c.forget(id)
		return nil, err
	}

	select {
	case <-ctx.Done():
		c.forget(id)
		return nil, ctx.Err()
	case resp := <-ch:
		if resp.Error != nil {
			msg := resp.Error.Message
			if resp.Error.Data != nil {
				if b, err := json.Marshal(resp.Error.Data); err == nil && len(b) > 2 {
					msg += ": " + string(b)
				}
			}
			return nil, fmt.Errorf("%s: %s", method, msg)
		}
		return resp.Result, nil
	}
}

// notify sends a notification (no id, no response).
func (c *Client) notify(method string, params any) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return c.write(rpcRequest{JSONRPC: "2.0", Method: method, Params: params})
}

// write marshals and writes one newline-delimited JSON-RPC message. Callers
// hold writeMu.
func (c *Client) write(msg any) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if _, err := c.out.Write(data); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	return nil
}

// forget drops a pending request (timeout / write failure).
func (c *Client) forget(id int64) {
	c.pendingMu.Lock()
	delete(c.pending, id)
	c.pendingMu.Unlock()
}

// readLoop dispatches incoming messages until the stream ends.
func (c *Client) readLoop() {
	defer close(c.readDone)

	scanner := bufio.NewScanner(c.in)
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)

	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var msg rpcMessage
		if err := json.Unmarshal(line, &msg); err != nil {
			continue // a chatty server may interleave junk; keep reading
		}
		if msg.Method != "" {
			c.handleServerMessage(msg)
			continue
		}
		var id int64
		if err := json.Unmarshal(msg.ID, &id); err != nil {
			continue
		}
		c.pendingMu.Lock()
		ch := c.pending[id]
		delete(c.pending, id)
		c.pendingMu.Unlock()
		if ch != nil {
			ch <- rpcResponse{Result: msg.Result, Error: msg.Error}
		}
	}

	// the server went away: fail everything still waiting and mark the
	// connection closed so new calls fail fast instead of timing out
	c.writeMu.Lock()
	c.closed = true
	c.writeMu.Unlock()

	c.pendingMu.Lock()
	pending := c.pending
	c.pending = map[int64]chan rpcResponse{}
	c.pendingMu.Unlock()
	errMsg := "server closed the connection"
	if err := scanner.Err(); err != nil {
		errMsg = err.Error()
	}
	for _, ch := range pending {
		ch <- rpcResponse{Error: &rpcError{Code: -32000, Message: errMsg}}
	}
}

// handleServerMessage answers requests the server sends us (the spec lets
// servers ping clients and ask for roots/sampling). We advertise no client
// capabilities, so everything but ping is refused cleanly.
func (c *Client) handleServerMessage(msg rpcMessage) {
	isRequest := len(msg.ID) > 0 && string(msg.ID) != "null"
	if !isRequest {
		return // notifications (list_changed, logging) need no reply
	}

	var rawID any
	if err := json.Unmarshal(msg.ID, &rawID); err != nil {
		return
	}

	switch msg.Method {
	case "ping":
		c.respond(rawID, map[string]any{})
	case "roots/list":
		c.respond(rawID, map[string]any{"roots": []any{}})
	default:
		c.respondError(rawID, -32601, "method not found: "+msg.Method)
	}
}

// respond writes a successful response to a server request.
func (c *Client) respond(id any, result any) {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = c.write(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

// respondError writes an error response to a server request.
func (c *Client) respondError(id any, code int, message string) {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = c.write(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error":   map[string]any{"code": code, "message": message},
	})
}

// Close terminates the server and the reader loop.
func (c *Client) Close() error {
	c.closeOnce.Do(func() {
		c.writeMu.Lock()
		c.closed = true
		c.writeMu.Unlock()

		// closing stdin lets a well-behaved server exit on its own
		if c.out != nil {
			_ = c.out.Close()
		}

		// wait for the reader to drain stdout before Wait (os/exec requires
		// all reads to finish first); kill a server that ignores EOF
		select {
		case <-c.readDone:
		case <-time.After(2 * time.Second):
			if c.cmd != nil && c.cmd.Process != nil {
				_ = c.cmd.Process.Kill()
			}
			<-c.readDone
		}

		if c.cmd != nil {
			_ = c.cmd.Wait()
		}
		if c.in != nil {
			_ = c.in.Close()
		}
		if c.cleanup != nil {
			c.cleanup()
		}
	})
	return nil
}

// tailBuffer keeps the last max bytes written to it — enough to explain a
// server crash without holding an unbounded log.
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.max {
		t.buf = t.buf[len(t.buf)-t.max:]
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}
