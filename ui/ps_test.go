package ui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"
)

// psTestServer stubs GET /api/ps with the given raw JSON body.
func psTestServer(t *testing.T, body string) *httptest.Server {
	t.Helper()
	orig := ollama.BaseURL
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/ps" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(body))
	}))
	ollama.BaseURL = ts.URL
	t.Cleanup(func() {
		ollama.BaseURL = orig
		ts.Close()
	})
	return ts
}

// TestPsCommandShowsLoadedModels verifies /ps renders model, VRAM and the
// unload hint.
func TestPsCommandShowsLoadedModels(t *testing.T) {
	psTestServer(t, `{"models":[{
		"name":"llama3.2:latest",
		"model":"llama3.2:latest",
		"digest":"sha256:abc",
		"size":4102761216,
		"size_vram":4000000000,
		"expires_at":"2030-01-01T00:00:00.000000000Z"
	}]}`)

	a := searchChatApp(t)
	a.input.SetValue("/ps")
	cmd := a.SlashCommand()
	runCmd(a, cmd)

	msg := lastSystem(a)
	for _, want := range []string{"llama3.2", "on GPU", "loaded in memory", "/ctx keep 0"} {
		if !strings.Contains(msg, want) {
			t.Errorf("ps card missing %q: %q", want, msg)
		}
	}
}

// TestPsCommandEmpty verifies the no-models card.
func TestPsCommandEmpty(t *testing.T) {
	psTestServer(t, `{"models":[]}`)

	a := searchChatApp(t)
	a.input.SetValue("/ps")
	cmd := a.SlashCommand()
	runCmd(a, cmd)

	if msg := lastSystem(a); !strings.Contains(msg, "No models are loaded") {
		t.Errorf("expected empty card, got %q", msg)
	}
}

// TestPsCommandFailure surfaces API errors as a system note.
func TestPsCommandFailure(t *testing.T) {
	orig := ollama.BaseURL
	// nothing listens on this port
	ollama.BaseURL = "http://127.0.0.1:1"
	t.Cleanup(func() { ollama.BaseURL = orig })

	a := searchChatApp(t)
	a.input.SetValue("/ps")
	cmd := a.SlashCommand()
	runCmd(a, cmd)

	if msg := lastSystem(a); !strings.Contains(msg, "/ps failed") {
		t.Errorf("expected failure note, got %q", msg)
	}
}
