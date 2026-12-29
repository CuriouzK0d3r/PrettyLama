package ollama

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestServerVersion verifies GET /api/version parsing and the error path
// for a non-200 response.
func TestServerVersion(t *testing.T) {
	orig := BaseURL
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/version" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"version":"0.12.10"}`))
	}))
	BaseURL = ts.URL
	t.Cleanup(func() {
		BaseURL = orig
		ts.Close()
	})

	v, err := ServerVersion()
	if err != nil {
		t.Fatalf("ServerVersion: %v", err)
	}
	if v != "0.12.10" {
		t.Errorf("version = %q, want 0.12.10", v)
	}
}

func TestServerVersionError(t *testing.T) {
	orig := BaseURL
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	BaseURL = ts.URL
	t.Cleanup(func() {
		BaseURL = orig
		ts.Close()
	})

	if _, err := ServerVersion(); err == nil {
		t.Error("expected an error for a non-200 /api/version response")
	}
}

func TestServerVersionUnreachable(t *testing.T) {
	orig := BaseURL
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	ts.Close() // shut down immediately: connection must fail
	BaseURL = ts.URL
	t.Cleanup(func() { BaseURL = orig })

	if _, err := ServerVersion(); err == nil {
		t.Error("expected a connection error for an unreachable server")
	}
}
