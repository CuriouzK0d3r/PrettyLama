package ollama

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestListRunning verifies GET /api/ps parsing: name, sizes and expiry.
func TestListRunning(t *testing.T) {
	orig := BaseURL
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/ps" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"models":[{
			"name":"llama3.2:latest",
			"model":"llama3.2:latest",
			"digest":"sha256:abc",
			"size":4102761216,
			"size_vram":4000000000,
			"expires_at":"2030-01-01T00:00:00.000000000Z"
		}]}`))
	}))
	BaseURL = ts.URL
	t.Cleanup(func() {
		BaseURL = orig
		ts.Close()
	})

	models, err := ListRunning()
	if err != nil {
		t.Fatalf("ListRunning: %v", err)
	}
	if len(models) != 1 {
		t.Fatalf("got %d models, want 1", len(models))
	}
	m := models[0]
	if m.Name != "llama3.2:latest" {
		t.Errorf("name = %q", m.Name)
	}
	if m.Size != 4102761216 {
		t.Errorf("size = %d", m.Size)
	}
	if m.SizeVRAM != 4000000000 {
		t.Errorf("size_vram = %d", m.SizeVRAM)
	}
	if m.ExpiresAt.IsZero() {
		t.Error("expires_at not parsed")
	}
}

// TestListRunningEmpty verifies an empty (but valid) /api/ps response.
func TestListRunningEmpty(t *testing.T) {
	orig := BaseURL
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"models":[]}`))
	}))
	BaseURL = ts.URL
	t.Cleanup(func() {
		BaseURL = orig
		ts.Close()
	})

	models, err := ListRunning()
	if err != nil {
		t.Fatalf("ListRunning: %v", err)
	}
	if len(models) != 0 {
		t.Errorf("got %d models, want 0", len(models))
	}
}

// TestChatStreamIncompleteStream verifies that a response body cut off
// before the final done chunk surfaces ErrStreamIncomplete instead of
// ending silently.
func TestChatStreamIncompleteStream(t *testing.T) {
	orig := BaseURL
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-ndjson")
		// two content chunks, then the handler returns without a done line
		w.Write([]byte(`{"model":"llama3.2","message":{"role":"assistant","content":"Hel"}}` + "\n"))
		w.Write([]byte(`{"model":"llama3.2","message":{"role":"assistant","content":"lo"}}` + "\n"))
	}))
	BaseURL = ts.URL
	t.Cleanup(func() {
		BaseURL = orig
		ts.Close()
	})

	ch := make(chan StreamEvent, 16)
	go ChatStream(context.Background(), "llama3.2", []Message{{Role: "user", Content: "hi"}}, false, nil, ch)

	var lastErr error
	sawContent := false
	for ev := range ch {
		if ev.Error != nil {
			lastErr = ev.Error
		}
		if ev.Content != "" {
			sawContent = true
		}
	}
	if !sawContent {
		t.Error("expected content chunks before the drop")
	}
	if !errors.Is(lastErr, ErrStreamIncomplete) {
		t.Errorf("stream ended with %v, want ErrStreamIncomplete", lastErr)
	}
}

// TestChatStreamDoneSuppressesIncomplete verifies that a well-formed
// response with a final done chunk never reports ErrStreamIncomplete.
func TestChatStreamDoneSuppressesIncomplete(t *testing.T) {
	orig := BaseURL
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.Write([]byte(`{"model":"llama3.2","message":{"role":"assistant","content":"Hi"},"done":true,"eval_count":2,"eval_duration":100000000}` + "\n"))
	}))
	BaseURL = ts.URL
	t.Cleanup(func() {
		BaseURL = orig
		ts.Close()
	})

	ch := make(chan StreamEvent, 16)
	go ChatStream(context.Background(), "llama3.2", []Message{{Role: "user", Content: "hi"}}, false, nil, ch)

	var doneEv *StreamEvent
	var lastErr error
	for ev := range ch {
		if ev.Error != nil {
			lastErr = ev.Error
		}
		if ev.Done {
			cp := ev
			doneEv = &cp
		}
	}
	if lastErr != nil {
		t.Fatalf("unexpected stream error: %v", lastErr)
	}
	if doneEv == nil || doneEv.Stats == nil || doneEv.Stats.EvalCount != 2 {
		t.Errorf("missing done chunk with stats: %+v", doneEv)
	}
}

// TestChatStreamCancelStaysSilent verifies that a canceled request (the esc
// path) produces neither an error event nor ErrStreamIncomplete.
func TestChatStreamCancelStaysSilent(t *testing.T) {
	orig := BaseURL
	// the handler stalls on this channel: servers notice a disconnected
	// client only on the next read/write, so the test (not the request
	// context) ends the stall for a deterministic teardown
	stall := make(chan struct{})
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.Write([]byte(`{"model":"llama3.2","message":{"role":"assistant","content":"Hel"}}` + "\n"))
		<-stall
	}))
	BaseURL = ts.URL
	t.Cleanup(func() {
		close(stall)
		BaseURL = orig
		ts.Close()
	})

	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan StreamEvent, 16)
	go ChatStream(ctx, "llama3.2", []Message{{Role: "user", Content: "hi"}}, false, nil, ch)

	// give the stream a moment to deliver the first chunk, then cancel
	time.Sleep(50 * time.Millisecond)
	cancel()

	// drain until the channel closes; no error may appear
	for ev := range ch {
		if ev.Error != nil {
			t.Fatalf("canceled stream surfaced %v, want silence", ev.Error)
		}
	}
}
