package oneshot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"
	"github.com/CuriouzK0d3r/PrettyLama/storage"
)

// chatServer streams chunks as an Ollama /api/chat reply and records the
// decoded request body.
func chatServer(t *testing.T, chunks []string, got *map[string]any) {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" {
			http.NotFound(w, r)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if got != nil {
			_ = json.Unmarshal(body, got)
		}
		for _, c := range chunks {
			b, _ := json.Marshal(map[string]any{"message": map[string]any{"role": "assistant", "content": c}, "done": false})
			fmt.Fprintf(w, "%s\n", b)
		}
		fmt.Fprintln(w, `{"message":{"role":"assistant","content":""},"done":true,"eval_count":3}`)
	}))
	t.Cleanup(ts.Close)
	orig := ollama.BaseURL
	ollama.BaseURL = ts.URL
	t.Cleanup(func() { ollama.BaseURL = orig })
}

func TestRunStreamsReplyAndAddsTrailingNewline(t *testing.T) {
	var req map[string]any
	chatServer(t, []string{"Hel", "lo"}, &req)

	var out strings.Builder
	err := Run(context.Background(), Request{Model: "llama3.2", Prompt: "say hi", System: "be brief"}, &out)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.String() != "Hello\n" {
		t.Fatalf("output = %q, want %q", out.String(), "Hello\n")
	}
	if req["model"] != "llama3.2" {
		t.Errorf("model = %v", req["model"])
	}
	msgs, _ := req["messages"].([]any)
	if len(msgs) != 2 {
		t.Fatalf("messages = %v, want system + user", msgs)
	}
	if m := msgs[0].(map[string]any); m["role"] != "system" || m["content"] != "be brief" {
		t.Errorf("system message = %v", m)
	}
	if m := msgs[1].(map[string]any); m["role"] != "user" || m["content"] != "say hi" {
		t.Errorf("user message = %v", m)
	}
}

func TestRunValidatesInput(t *testing.T) {
	if err := Run(context.Background(), Request{Prompt: "hi"}, io.Discard); !errors.Is(err, ErrNoModel) {
		t.Errorf("missing model: err = %v, want ErrNoModel", err)
	}
	if err := Run(context.Background(), Request{Model: "m", Prompt: "  "}, io.Discard); !errors.Is(err, ErrEmpty) {
		t.Errorf("empty prompt: err = %v, want ErrEmpty", err)
	}
}

func TestRunReportsServerError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"model 'nope' not found"}`, http.StatusNotFound)
	}))
	defer ts.Close()
	orig := ollama.BaseURL
	ollama.BaseURL = ts.URL
	defer func() { ollama.BaseURL = orig }()

	err := Run(context.Background(), Request{Model: "nope", Prompt: "hi"}, io.Discard)
	if err == nil || err.Error() != "model 'nope' not found" {
		t.Fatalf("err = %v, want the server's message without the JSON wrapper", err)
	}
}

func TestUserMessage(t *testing.T) {
	cases := []struct{ prompt, input, want string }{
		{"review", "", "review"},
		{"", "diff --git a b\n", "diff --git a b"},
		{"review this", "line1\nline2\n", "review this\n\n```\nline1\nline2\n```"},
	}
	for _, c := range cases {
		if got := UserMessage(c.prompt, c.input); got != c.want {
			t.Errorf("UserMessage(%q, %q) = %q, want %q", c.prompt, c.input, got, c.want)
		}
	}
}

func TestOptionsFromConfigSkipsUnsetValues(t *testing.T) {
	var req map[string]any
	chatServer(t, []string{"ok"}, &req)

	cfg := &storage.Config{Temperature: -1, TopP: 0.9, TopK: 40, NumCtx: 8192}
	if err := Run(context.Background(), Request{Model: "m", Prompt: "hi", Options: OptionsFromConfig(cfg)}, io.Discard); err != nil {
		t.Fatalf("Run: %v", err)
	}
	opts, _ := req["options"].(map[string]any)
	if _, ok := opts["temperature"]; ok {
		t.Errorf("temperature -1 (unset) was sent: %v", opts)
	}
	if opts["top_p"] != 0.9 || opts["top_k"] != float64(40) || opts["num_ctx"] != float64(8192) {
		t.Errorf("options = %v, want top_p, top_k and num_ctx", opts)
	}
	if OptionsFromConfig(nil) != nil {
		t.Error("nil config should give no options")
	}
}
