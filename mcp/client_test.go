package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

// serverEnd is the fake server side of an in-memory MCP connection. It never
// touches *testing.T (the helper goroutines outlive the test body), so
// failures surface as nil reads / dropped writes in the assertions instead.
type serverEnd struct {
	r  *bufio.Reader
	w  *io.PipeWriter
	mu sync.Mutex
}

// newTestPair wires a Client to a scripted server over io.Pipe pairs.
func newTestPair(t *testing.T) (*Client, *serverEnd) {
	t.Helper()
	toClientR, toClientW := io.Pipe()
	toServerR, toServerW := io.Pipe()
	c := newClient(toClientR, toServerW)
	se := &serverEnd{r: bufio.NewReader(toServerR), w: toClientW}
	t.Cleanup(func() {
		_ = toClientW.Close() // EOF the client reader
		_ = toServerW.Close()
		_ = toServerR.Close()
		_ = toClientR.Close()
	})
	return c, se
}

// read decodes one message the client sent (nil on EOF).
func (s *serverEnd) read() map[string]any {
	line, err := s.r.ReadString('\n')
	if err != nil {
		return nil
	}
	var msg map[string]any
	if err := json.Unmarshal([]byte(line), &msg); err != nil {
		return nil
	}
	return msg
}

// send writes one raw message to the client.
func (s *serverEnd) send(v any) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = s.w.Write(append(data, '\n'))
}

func (s *serverEnd) respond(id any, result any) {
	s.send(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func (s *serverEnd) respondErr(id any, code int, message string) {
	s.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error":   map[string]any{"code": code, "message": message},
	})
}

func TestInitializeHandshake(t *testing.T) {
	c, srv := newTestPair(t)

	go func() {
		req := srv.read()
		if req == nil || req["method"] != "initialize" {
			return
		}
		params, _ := req["params"].(map[string]any)
		if params["protocolVersion"] != ProtocolVersion {
			return
		}
		srv.respond(req["id"], map[string]any{
			"protocolVersion": ProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "fake-server", "version": "9.9"},
		})
		_ = srv.read() // notifications/initialized
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.initialize(ctx); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	if got := c.ServerInfo(); got.Name != "fake-server" || got.Version != "9.9" {
		t.Errorf("server info = %+v", got)
	}
}

func TestListTools(t *testing.T) {
	c, srv := newTestPair(t)

	go func() {
		req := srv.read()
		if req == nil {
			return
		}
		srv.respond(req["id"], map[string]any{"tools": []any{
			map[string]any{
				"name":        "read_notes",
				"description": "Read a note",
				"inputSchema": map[string]any{
					"type":       "object",
					"properties": map[string]any{"id": map[string]any{"type": "string"}},
					"required":   []any{"id"},
				},
			},
			map[string]any{"name": "list_notes", "description": "List notes"},
		}})
	}()

	tools, err := c.ListTools(context.Background())
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if len(tools) != 2 {
		t.Fatalf("got %d tools, want 2", len(tools))
	}
	if tools[0].Name != "read_notes" || tools[0].Description != "Read a note" {
		t.Errorf("tool[0] = %+v", tools[0])
	}
	if tools[0].InputSchema["type"] != "object" {
		t.Errorf("input schema = %+v", tools[0].InputSchema)
	}
	if tools[1].InputSchema != nil {
		t.Errorf("tool without schema should stay nil, got %+v", tools[1].InputSchema)
	}
}

func TestCallTool(t *testing.T) {
	c, srv := newTestPair(t)

	go func() {
		req := srv.read()
		if req == nil || req["method"] != "tools/call" {
			return
		}
		params, _ := req["params"].(map[string]any)
		if params["name"] != "read_notes" {
			return
		}
		args, _ := params["arguments"].(map[string]any)
		if args["id"] != "42" {
			return
		}
		srv.respond(req["id"], map[string]any{
			"content": []any{
				map[string]any{"type": "text", "text": "note body"},
			},
		})
	}()

	res, err := c.CallTool(context.Background(), "read_notes", map[string]any{"id": "42"})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if len(res.Content) != 1 || res.Content[0].Text != "note body" {
		t.Errorf("result = %+v", res)
	}
	if res.IsError {
		t.Error("IsError should be false")
	}
}

func TestCallToolIsError(t *testing.T) {
	c, srv := newTestPair(t)

	go func() {
		if req := srv.read(); req != nil {
			srv.respond(req["id"], map[string]any{
				"content": []any{map[string]any{"type": "text", "text": "boom"}},
				"isError": true,
			})
		}
	}()

	res, err := c.CallTool(context.Background(), "explode", nil)
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if !res.IsError || res.Content[0].Text != "boom" {
		t.Errorf("result = %+v", res)
	}
}

func TestRPCErrorSurfaces(t *testing.T) {
	c, srv := newTestPair(t)

	go func() {
		if req := srv.read(); req != nil {
			srv.respondErr(req["id"], -32602, "invalid params")
		}
	}()

	_, err := c.ListTools(context.Background())
	if err == nil || !strings.Contains(err.Error(), "invalid params") {
		t.Fatalf("error = %v, want 'invalid params'", err)
	}
}

func TestReadLoopFailureFailsPending(t *testing.T) {
	c, srv := newTestPair(t)

	// read the request but close the stream instead of answering
	go func() {
		_ = srv.read()
		_ = srv.w.Close()
	}()

	_, err := c.ListTools(context.Background())
	if err == nil || !strings.Contains(err.Error(), "closed") {
		t.Fatalf("error = %v, want a closed-connection error", err)
	}
}

func TestCallTimeout(t *testing.T) {
	c, srv := newTestPair(t)

	// drain the request so the client's pipe write completes, then stay
	// silent: the context must end the call
	go func() { _ = srv.read() }()

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := c.ListTools(ctx)
	if err == nil {
		t.Fatal("expected a timeout error")
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("timeout took too long: %v", time.Since(start))
	}
}

// TestServerPingAnswered verifies the client answers server-initiated pings
// with the original (string) id and an empty result.
func TestServerPingAnswered(t *testing.T) {
	_, srv := newTestPair(t)

	srv.send(map[string]any{"jsonrpc": "2.0", "id": "srv-1", "method": "ping"})
	reply := srv.read()
	if reply == nil {
		t.Fatal("no ping reply")
	}
	if reply["id"] != "srv-1" {
		t.Errorf("reply id = %v, want srv-1", reply["id"])
	}
	if reply["result"] == nil {
		t.Errorf("ping reply missing result: %v", reply)
	}
}

// TestUnknownServerRequestRefused verifies method-not-found responses for
// capabilities we do not advertise.
func TestUnknownServerRequestRefused(t *testing.T) {
	_, srv := newTestPair(t)

	srv.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      7,
		"method":  "sampling/createMessage",
		"params":  map[string]any{},
	})
	reply := srv.read()
	if reply == nil {
		t.Fatal("no error reply")
	}
	errObj, _ := reply["error"].(map[string]any)
	code, _ := errObj["code"].(float64)
	if code != -32601 {
		t.Errorf("error = %v, want code -32601", reply["error"])
	}
}

func TestStartRejectsEmptyCommand(t *testing.T) {
	if _, err := Start(context.Background(), "empty", ServerConfig{}); err == nil {
		t.Fatal("expected an error for a server without a command")
	}
}

func TestStartMissingBinary(t *testing.T) {
	if _, err := Start(context.Background(), "nope", ServerConfig{
		Command: "definitely-not-a-real-binary-xyz",
	}); err == nil {
		t.Fatal("expected spawn to fail for a missing binary")
	}
}

func TestTailBufferKeepsLastBytes(t *testing.T) {
	tb := &tailBuffer{max: 8}
	tb.Write([]byte("abcdef"))
	tb.Write([]byte("ghijkl"))
	if got := tb.String(); got != "efghijkl" {
		t.Errorf("tail = %q, want efghijkl", got)
	}
}
