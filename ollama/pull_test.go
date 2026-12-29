package ollama

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// pullTestServer serves NDJSON lines for /api/pull plus stubs for the
// delete/show endpoints.
func pullTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	orig := BaseURL
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-ndjson")
		switch r.URL.Path {
		case "/api/pull":
			lines := []string{
				`{"status":"pulling manifest"}`,
				`{"status":"downloading","digest":"sha256:abc","total":100,"completed":25}`,
				`{"status":"downloading","digest":"sha256:abc","total":100,"completed":75}`,
				`{"status":"success"}`,
			}
			for _, l := range lines {
				w.Write([]byte(l + "\n"))
			}
		case "/api/delete":
			w.WriteHeader(http.StatusOK)
		case "/api/tags":
			json.NewEncoder(w).Encode(map[string]any{"models": []any{}})
		case "/api/show":
			json.NewEncoder(w).Encode(map[string]any{
				"details": map[string]any{
					"family":             "llama",
					"parameter_size":     "3.2B",
					"quantization_level": "Q4_K_M",
				},
				"model_info": map[string]any{"general.parameter_count": float64(3210000000)},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	BaseURL = ts.URL
	t.Cleanup(func() {
		BaseURL = orig
		ts.Close()
	})
	return ts
}

func TestPullEventPercent(t *testing.T) {
	if p := (PullEvent{}).Percent(); p != -1 {
		t.Errorf("empty event Percent = %d, want -1", p)
	}
	if p := (PullEvent{Total: 100, Completed: 25}).Percent(); p != 25 {
		t.Errorf("Percent = %d, want 25", p)
	}
	if p := (PullEvent{Total: 100, Completed: 1000}).Percent(); p != 100 {
		t.Errorf("Percent clamp = %d, want 100", p)
	}
}

func TestPullModelStreamsProgress(t *testing.T) {
	pullTestServer(t)

	ch := make(chan PullEvent, 16)
	go PullModel(context.Background(), "llama3.2:3b", ch)

	var events []PullEvent
	for ev := range ch {
		events = append(events, ev)
	}

	var statuses []string
	for _, ev := range events {
		statuses = append(statuses, ev.Status)
	}
	if len(events) != 4 {
		t.Fatalf("expected 4 events, got %d: %v", len(events), statuses)
	}
	if events[0].Status != "pulling manifest" {
		t.Errorf("first event = %q, want pulling manifest", events[0].Status)
	}
	if events[1].Completed != 25 || events[1].Total != 100 {
		t.Errorf("progress event = %+v, want 25/100", events[1])
	}
	if last := events[len(events)-1]; last.Status != "success" {
		t.Errorf("last event = %q, want success", last.Status)
	}
}

func TestPullModelCancels(t *testing.T) {
	pullTestServer(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := make(chan PullEvent)
	go PullModel(ctx, "llama3.2:3b", ch)

	var got int
	for ev := range ch {
		got++
		if got == 2 {
			cancel()
		}
		if ev.Error != "" {
			t.Fatalf("unexpected error: %s", ev.Error)
		}
	}
	if got >= 4 {
		t.Errorf("canceled pull should stop early, got %d events", got)
	}
}

func TestDeleteModelAndShow(t *testing.T) {
	srv := pullTestServer(t)

	if err := DeleteModel("llama3.2:3b"); err != nil {
		t.Fatalf("DeleteModel: %v", err)
	}

	details, err := ShowModel("llama3.2:3b")
	if err != nil {
		t.Fatalf("ShowModel: %v", err)
	}
	if details.Family != "llama" || details.ParameterSize != "3.2B" || details.Quantization != "Q4_K_M" {
		t.Errorf("details = %+v", details)
	}
	if _, ok := details.ModelParams["general.parameter_count"]; !ok {
		t.Error("model params should include general.parameter_count")
	}
	if !strings.HasPrefix(srv.URL, "http") {
		t.Error("sanity")
	}
}
