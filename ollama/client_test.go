package ollama

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestResolveBaseURL(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", "http://localhost:11434"},
		{"127.0.0.1:11434", "http://127.0.0.1:11434"},
		{"http://localhost:11434", "http://localhost:11434"},
		{"https://example.com/", "https://example.com"},
		{"  http://host:9/  ", "http://host:9"},
	}
	for _, c := range cases {
		if got := ResolveBaseURL(c.in); got != c.want {
			t.Errorf("ResolveBaseURL(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestParseBaseURL(t *testing.T) {
	cases := []struct{ in, want string }{
		{"192.168.1.50", "http://192.168.1.50:11434"},
		{"myserver.local", "http://myserver.local:11434"},
		{"myserver.local:11434", "http://myserver.local:11434"},
		{"http://192.168.1.50:11434", "http://192.168.1.50:11434"},
		{"http://ollama.example.com", "http://ollama.example.com:11434"},
		{"https://ollama.example.com", "https://ollama.example.com"},
		{"https://ollama.example.com/", "https://ollama.example.com"},
		{"  http://h:9/  ", "http://h:9"},
		{"http://[::1]:11434", "http://[::1]:11434"},
	}
	for _, c := range cases {
		got, err := ParseBaseURL(c.in)
		if err != nil {
			t.Errorf("ParseBaseURL(%q) unexpected error: %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("ParseBaseURL(%q) = %q, want %q", c.in, got, c.want)
		}
	}

	bad := []string{"", "   ", "foo bar", "ftp://host", "host:notaport", "http://"}
	for _, in := range bad {
		if got, err := ParseBaseURL(in); err == nil {
			t.Errorf("ParseBaseURL(%q) = %q, want error", in, got)
		}
	}
}

func TestFormatModelName(t *testing.T) {
	cases := []struct{ in, want string }{
		{"llama3.2:latest", "llama3.2"},
		{"llama3.2:3b", "llama3.2:3b"},
		{"gemma3", "gemma3"},
	}
	for _, c := range cases {
		if got := FormatModelName(c.in); got != c.want {
			t.Errorf("FormatModelName(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestFormatSize(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{0, "cloud"},
		{-1, "cloud"},
		{512, "512 B"},
		{2048, "2.0 KB"},
		{4102761216, "3.8 GB"},
	}
	for _, c := range cases {
		if got := FormatSize(c.in); got != c.want {
			t.Errorf("FormatSize(%d) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestFormatTimeAgo(t *testing.T) {
	cases := []struct {
		ago  time.Duration
		want string
	}{
		{30 * time.Second, "just now"},
		{5 * time.Minute, "5m ago"},
		{3 * time.Hour, "3h ago"},
		{2 * 24 * time.Hour, "2d ago"},
		{10 * 24 * time.Hour, "1w ago"},
		{60 * 24 * time.Hour, "2mo ago"},
	}
	for _, c := range cases {
		got := FormatTimeAgo(time.Now().Add(-c.ago))
		if got != c.want {
			t.Errorf("FormatTimeAgo(-%v) = %q, want %q", c.ago, got, c.want)
		}
	}
}

func TestStatsTokPerSecAndTokenCount(t *testing.T) {
	s := Stats{EvalCount: 100, EvalDuration: 2 * int64(time.Second)}
	if got := s.TokPerSec(); got != 50 {
		t.Errorf("TokPerSec = %v, want 50", got)
	}
	if s.EvalDuration <= 0 {
		// unreachable; guards the zero branch below
		t.FailNow()
	}
	if got := (Stats{}).TokPerSec(); got != 0 {
		t.Errorf("TokPerSec with no duration = %v, want 0", got)
	}
	if got := s.TokenCount(); got != 100 {
		t.Errorf("TokenCount = %d, want 100", got)
	}
}

func TestOptionBuilders(t *testing.T) {
	r := ChatRequest{}
	for _, opt := range []Option{
		WithKeepAlive("5m"),
		WithNumCtx(8192),
		WithTemperature(0.7),
		WithTopP(0.9),
		WithTopK(40),
		WithSeed(42),
		WithNumPredict(512),
		WithRepeatPenalty(1.1),
		WithOption("custom", "value"),
		nil, // nil options must be skipped, not panicked on
	} {
		if opt != nil {
			opt(&r)
		}
	}
	if r.KeepAlive != "5m" {
		t.Errorf("KeepAlive = %v, want 5m", r.KeepAlive)
	}
	want := map[string]any{
		"num_ctx":        8192,
		"temperature":    0.7,
		"top_p":          0.9,
		"top_k":          40,
		"seed":           42,
		"num_predict":    512,
		"repeat_penalty": 1.1,
		"custom":         "value",
	}
	for k, v := range want {
		if got, ok := r.Options[k]; !ok || got != v {
			t.Errorf("Options[%q] = %v (%t), want %v", k, got, ok, v)
		}
	}
}

func TestOptionFromConfig(t *testing.T) {
	opts := OptionFromConfig("5m", 4096)
	r := ChatRequest{}
	for _, o := range opts {
		o(&r)
	}
	if r.KeepAlive != "5m" {
		t.Errorf("KeepAlive = %v, want 5m", r.KeepAlive)
	}
	if r.Options["num_ctx"] != 4096 {
		t.Errorf("num_ctx = %v, want 4096", r.Options["num_ctx"])
	}

	// numeric keep_alive strings become ints (Ollama's minutes form)
	opts = OptionFromConfig("10", 0)
	r = ChatRequest{}
	for _, o := range opts {
		o(&r)
	}
	if r.KeepAlive != 10 {
		t.Errorf("numeric KeepAlive = %T(%v), want int 10", r.KeepAlive, r.KeepAlive)
	}

	// empty config means no options at all
	if got := OptionFromConfig("  ", 0); len(got) != 0 {
		t.Errorf("empty config produced %d options, want 0", len(got))
	}
}

func TestToolArgHelpers(t *testing.T) {
	// toolArgString renders strings, bytes, objects and nil
	if got := toolArgString(nil); got != "" {
		t.Errorf("toolArgString(nil) = %q, want empty", got)
	}
	if got := toolArgString(`{"a":1}`); got != `{"a":1}` {
		t.Errorf("toolArgString(string) = %q", got)
	}
	if got := toolArgString([]byte(`{"b":2}`)); got != `{"b":2}` {
		t.Errorf("toolArgString([]byte) = %q", got)
	}
	if got := toolArgString(map[string]any{"a": float64(1)}); got != `{"a":1}` {
		t.Errorf("toolArgString(map) = %q, want {\"a\":1}", got)
	}

	// accumulate joins fragments in order
	if got := accumulateToolArgs(`{"a"`, `:1}`); got != `{"a":1}` {
		t.Errorf("accumulateToolArgs = %q", got)
	}

	// reassemble turns valid JSON into a map, keeps junk as a string
	m, ok := reassembleToolArgs(`{"path":"main.go"}`).(map[string]any)
	if !ok || m["path"] != "main.go" {
		t.Errorf("reassembleToolArgs(json) = %#v", m)
	}
	if got := reassembleToolArgs("  "); len(got.(map[string]any)) != 0 {
		t.Errorf("reassembleToolArgs(empty) = %#v, want empty map", got)
	}
	if got := reassembleToolArgs("not json"); got != "not json" {
		t.Errorf("reassembleToolArgs(junk) = %#v, want raw string", got)
	}
}

// TestChatStreamAccumulatesToolCalls verifies that tool-call fragments
// streamed across several chunks are reassembled into one JSON argument
// object per call (agent mode depends on this).
func TestChatStreamAccumulatesToolCalls(t *testing.T) {
	orig := BaseURL
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-ndjson")
		lines := []string{
			`{"model":"m","message":{"role":"assistant","tool_calls":[{"index":0,"function":{"name":"read_file","arguments":"{\"pa"}}]}}`,
			`{"model":"m","message":{"role":"assistant","tool_calls":[{"index":0,"function":{"arguments":"th\":\"main.go\"}"}}]}}`,
			`{"model":"m","message":{"role":"assistant","content":""},"done":true,"eval_count":1,"eval_duration":1000000}`,
		}
		for _, l := range lines {
			w.Write([]byte(l + "\n"))
		}
	}))
	BaseURL = ts.URL
	t.Cleanup(func() {
		BaseURL = orig
		ts.Close()
	})

	ch := make(chan StreamEvent, 16)
	go ChatStream(context.Background(), "m", []Message{{Role: "user", Content: "hi"}}, false, nil, ch)

	var toolCalls []ToolCall
	var lastErr error
	for ev := range ch {
		if ev.Error != nil {
			lastErr = ev.Error
		}
		if len(ev.ToolCalls) > 0 {
			toolCalls = ev.ToolCalls
		}
	}
	if lastErr != nil {
		t.Fatalf("unexpected stream error: %v", lastErr)
	}
	if len(toolCalls) != 1 {
		t.Fatalf("got %d tool calls, want 1", len(toolCalls))
	}
	call := toolCalls[0]
	if call.Function.Name != "read_file" {
		t.Errorf("tool name = %q, want read_file", call.Function.Name)
	}
	args, ok := call.Function.Arguments.(map[string]any)
	if !ok {
		t.Fatalf("arguments = %#v, want map", call.Function.Arguments)
	}
	if args["path"] != "main.go" {
		t.Errorf("args[path] = %v, want main.go", args["path"])
	}
}

// TestListModels verifies GET /api/tags parsing plus its error paths.
func TestListModels(t *testing.T) {
	orig := BaseURL
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tags" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"models":[
			{"name":"llama3.2:latest","modified_at":"2025-01-01T00:00:00Z","size":2019393189,"digest":"sha256:abc"}
		]}`))
	}))
	BaseURL = ts.URL
	t.Cleanup(func() {
		BaseURL = orig
		ts.Close()
	})

	models, err := ListModels()
	if err != nil {
		t.Fatalf("ListModels: %v", err)
	}
	if len(models) != 1 {
		t.Fatalf("got %d models, want 1", len(models))
	}
	if models[0].Name != "llama3.2:latest" || models[0].Size != 2019393189 {
		t.Errorf("model = %+v", models[0])
	}
	if models[0].ModifiedAt.IsZero() {
		t.Error("modified_at not parsed")
	}
}

func TestListModelsError(t *testing.T) {
	orig := BaseURL
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusForbidden)
	}))
	BaseURL = ts.URL
	t.Cleanup(func() {
		BaseURL = orig
		ts.Close()
	})

	if _, err := ListModels(); err == nil {
		t.Error("expected an error for a non-200 /api/tags response")
	}
}

// TestFetchURL verifies success, the max-bytes cap and non-2xx errors.
func TestFetchURL(t *testing.T) {
	orig := BaseURL
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("<html>hello</html>"))
		case "/truncated":
			w.Write([]byte("abcdef"))
		default:
			http.Error(w, "missing", http.StatusNotFound)
		}
	}))
	BaseURL = ts.URL
	t.Cleanup(func() {
		BaseURL = orig
		ts.Close()
	})

	body, ct, err := FetchURL(ts.URL+"/ok", 1024)
	if err != nil {
		t.Fatalf("FetchURL: %v", err)
	}
	if string(body) != "<html>hello</html>" || ct != "text/html" {
		t.Errorf("body = %q, content-type = %q", body, ct)
	}

	// maxBytes caps the read
	body, _, err = FetchURL(ts.URL+"/truncated", 3)
	if err != nil {
		t.Fatalf("FetchURL truncated: %v", err)
	}
	if len(body) != 3 {
		t.Errorf("capped body = %q, want 3 bytes", body)
	}

	// non-2xx becomes an error that carries the content type
	_, ct, err = FetchURL(ts.URL+"/missing", 1024)
	if err == nil {
		t.Error("expected an error for a 404 fetch")
	}
	if ct == "" {
		t.Error("content type should still be reported on error")
	}
}

func TestRandomLlamaFact(t *testing.T) {
	if RandomLlamaFact() == "" {
		t.Error("RandomLlamaFact returned an empty string")
	}
}
