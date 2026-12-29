package ollama

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
)

// webSearchTestServer serves /api/web_search at the given status/body and
// returns the server so tests can read the recorded Authorization header
// (srv.authHeader) after calling WebSearch. The header is guarded because
// the handler runs on its own goroutine.
type webSearchTestServer struct {
	*httptest.Server
	mu      sync.Mutex
	gotAuth string
}

func newWebSearchTestServer(t *testing.T, status int, body string) *webSearchTestServer {
	t.Helper()
	origURL := WebSearchURL
	origKey := APIKey
	origEnv := os.Getenv("OLLAMA_API_KEY")
	os.Unsetenv("OLLAMA_API_KEY")
	APIKey = ""

	srv := &webSearchTestServer{}
	srv.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		srv.mu.Lock()
		srv.gotAuth = r.Header.Get("Authorization")
		srv.mu.Unlock()
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	WebSearchURL = srv.URL + "/api/web_search"
	t.Cleanup(func() {
		WebSearchURL = origURL
		APIKey = origKey
		if origEnv != "" {
			os.Setenv("OLLAMA_API_KEY", origEnv)
		}
		srv.Close()
	})
	return srv
}

func (s *webSearchTestServer) authHeader() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gotAuth
}

func TestWebSearchRequiresKey(t *testing.T) {
	newWebSearchTestServer(t, http.StatusOK, `{}`)

	if _, err := WebSearch("llamas", 3); err == nil {
		t.Error("expected an error when no API key is configured")
	}
}

func TestWebSearchSendsKeyAndParsesResults(t *testing.T) {
	srv := newWebSearchTestServer(t, http.StatusOK, `{"results":[
		{"title":"Llamas","url":"https://en.wikipedia.org/wiki/Llama","content":"Llamas are…"},
		{"title":"More","url":"https://example.com/more","content":"Extra reading"}
	]}`)
	APIKey = "test-key"

	results, err := WebSearch("llamas", 2)
	if err != nil {
		t.Fatalf("WebSearch: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("got %d results, want 2", len(results))
	}
	if results[0].Title != "Llamas" || results[0].URL != "https://en.wikipedia.org/wiki/Llama" {
		t.Errorf("first result = %+v", results[0])
	}
	if srv.authHeader() != "Bearer test-key" {
		t.Errorf("Authorization = %q, want Bearer test-key", srv.authHeader())
	}
}

func TestWebSearchErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"unauthorized", http.StatusUnauthorized, `{"error":"unauthorized"}`, "unauthorized"},
		{"rate limit", http.StatusTooManyRequests, `{"error":"rate limit"}`, "rate limit"},
		{"server error", http.StatusInternalServerError, `boom`, "500"},
		{"bad json", http.StatusOK, `not json`, "decode"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			newWebSearchTestServer(t, c.status, c.body)
			APIKey = "test-key"

			_, err := WebSearch("llamas", 3)
			if err == nil {
				t.Fatalf("expected an error for %s", c.name)
			}
			if !strings.Contains(strings.ToLower(err.Error()), c.want) {
				t.Errorf("error %q should mention %q", err.Error(), c.want)
			}
		})
	}
}

func TestHasAPIKey(t *testing.T) {
	origEnv := os.Getenv("OLLAMA_API_KEY")
	origKey := APIKey
	t.Cleanup(func() {
		if origEnv != "" {
			os.Setenv("OLLAMA_API_KEY", origEnv)
		}
		APIKey = origKey
	})

	os.Unsetenv("OLLAMA_API_KEY")
	APIKey = ""
	if HasAPIKey() {
		t.Error("no key anywhere: HasAPIKey should be false")
	}

	APIKey = "persisted"
	if !HasAPIKey() {
		t.Error("persisted APIKey should count")
	}

	os.Setenv("OLLAMA_API_KEY", "from-env")
	APIKey = ""
	if !HasAPIKey() {
		t.Error("OLLAMA_API_KEY should count")
	}
}
