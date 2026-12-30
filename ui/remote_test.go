package ui

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CuriouzK0d3r/PrettyLama/internal/testhome"
	"github.com/CuriouzK0d3r/PrettyLama/ollama"
	"github.com/CuriouzK0d3r/PrettyLama/storage"

	tea "github.com/charmbracelet/bubbletea"
)

// stashBaseURL restores ollama.BaseURL when the test ends; call it before
// anything mutates the server address.
func stashBaseURL(t *testing.T) {
	t.Helper()
	prev := ollama.BaseURL
	t.Cleanup(func() { ollama.BaseURL = prev })
}

// tagsTestServer serves a fake /api/tags with the given models and points
// ollama.BaseURL at itself.
func tagsTestServer(t *testing.T, models []ollama.Model) *httptest.Server {
	t.Helper()
	stashBaseURL(t)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tags" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(ollama.ListResponse{Models: models})
	}))
	ollama.BaseURL = ts.URL
	return ts
}

func TestRemoteNoArgShowsCurrentServer(t *testing.T) {
	stashBaseURL(t)
	a := searchChatApp(t)

	a.input.SetValue("/remote")
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if len(a.messages) != 1 {
		t.Fatalf("messages = %d, want 1", len(a.messages))
	}
	msg := a.messages[0].Content
	if !strings.Contains(msg, ollama.BaseURL) {
		t.Errorf("notice should show current server %q: %q", ollama.BaseURL, msg)
	}
	if !strings.Contains(msg, "Usage") {
		t.Errorf("notice should include usage: %q", msg)
	}
}

func TestRemoteSwitchesServerAndReloads(t *testing.T) {
	stashBaseURL(t)
	ts := tagsTestServer(t, []ollama.Model{{Name: "mistral:7b", Size: 4109865608}})
	ollama.BaseURL = "http://placeholder:1" // so the switch isn't a no-op

	a := searchChatApp(t)
	a.input.SetValue("/remote " + ts.URL)
	_, cmd := a.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if ollama.BaseURL != ts.URL {
		t.Fatalf("BaseURL = %q, want %q", ollama.BaseURL, ts.URL)
	}
	if a.state != stateLoading {
		t.Fatalf("state = %v, want stateLoading during reload", a.state)
	}
	if a.pendingRemoteNotice == "" {
		t.Fatal("switch notice should be pending until models load")
	}

	// the returned cmd fetches models from the new server
	msg := cmd().(modelListMsg)
	if msg.err != nil {
		t.Fatalf("model list failed: %v", msg.err)
	}
	if len(msg.models) != 1 || msg.models[0].Name != "mistral:7b" {
		t.Fatalf("bad model list: %+v", msg.models)
	}

	a.Update(msg)
	if a.state != stateModelPicker {
		t.Fatalf("state = %v, want stateModelPicker after reload", a.state)
	}

	// notice is flushed into the transcript once models settle
	notified := false
	for _, m := range a.messages {
		if m.Role == "system" && strings.Contains(m.Content, ts.URL) {
			notified = true
		}
	}
	if !notified {
		t.Errorf("switch notice missing from transcript: %+v", a.messages)
	}

	// the setting persists to config.json
	cfg, err := storage.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BaseURL != ts.URL {
		t.Errorf("config base_url = %q, want %q", cfg.BaseURL, ts.URL)
	}
}

func TestRemoteResumeNoticeSurvivesAutoSelect(t *testing.T) {
	stashBaseURL(t)
	a := searchChatApp(t)
	a.cfg.LastModel = "llama3.2:latest"

	a.input.SetValue("/remote http://127.0.0.1:2")
	_, cmd := a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	_ = cmd // the real fetch would fail; feed the result directly instead

	a.Update(modelListMsg{models: []ollama.Model{{Name: "llama3.2:latest"}}})

	if a.state != stateChatting {
		t.Fatalf("state = %v, want stateChatting after auto-resume", a.state)
	}
	notified := false
	for _, m := range a.messages {
		if m.Role == "system" && strings.Contains(m.Content, "Ollama server switched") {
			notified = true
		}
	}
	if !notified {
		t.Errorf("switch notice should survive auto-resume: %+v", a.messages)
	}
}

func TestRemoteReset(t *testing.T) {
	stashBaseURL(t)
	ts := tagsTestServer(t, nil)

	a := searchChatApp(t)
	a.cfg.BaseURL = ts.URL
	ollama.BaseURL = ts.URL

	a.input.SetValue("/remote reset")
	_, cmd := a.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if ollama.BaseURL != "http://localhost:11434" {
		t.Fatalf("BaseURL = %q, want default", ollama.BaseURL)
	}
	if a.state != stateLoading {
		t.Fatalf("state = %v, want stateLoading", a.state)
	}
	if cmd == nil {
		t.Fatal("reset should reload models")
	}
	if a.pendingRemoteNotice == "" {
		t.Fatal("reset notice should be pending")
	}

	cfg, err := storage.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BaseURL != "" {
		t.Errorf("config base_url = %q, want cleared", cfg.BaseURL)
	}
}

func TestRemoteInvalidAddress(t *testing.T) {
	stashBaseURL(t)
	a := searchChatApp(t)
	before := ollama.BaseURL

	a.input.SetValue("/remote foo bar")
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if ollama.BaseURL != before {
		t.Errorf("invalid address must not change BaseURL")
	}
	if a.state != stateChatting {
		t.Errorf("state = %v, want stateChatting", a.state)
	}
	if len(a.messages) != 1 || !strings.Contains(a.messages[0].Content, "⚠") {
		t.Fatalf("expected error message, got %+v", a.messages)
	}

	a.messages = nil
	a.input.SetValue("/remote host:notaport")
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(a.messages) != 1 || !strings.Contains(a.messages[0].Content, "⚠") {
		t.Fatalf("expected error for bad port, got %+v", a.messages)
	}
}

func TestRemoteSameAddressNoop(t *testing.T) {
	stashBaseURL(t)
	a := searchChatApp(t)
	ollama.BaseURL = "http://127.0.0.1:9"

	a.input.SetValue("/remote http://127.0.0.1:9")
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if a.state != stateChatting {
		t.Errorf("same address should not reload, state = %v", a.state)
	}
	if len(a.messages) != 1 || !strings.Contains(a.messages[0].Content, "Already using") {
		t.Fatalf("expected noop message, got %+v", a.messages)
	}
}

func TestRemoteBareHostDefaultsPort(t *testing.T) {
	stashBaseURL(t)
	a := searchChatApp(t)

	a.input.SetValue("/remote 192.168.1.50")
	_, cmd := a.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if ollama.BaseURL != "http://192.168.1.50:11434" {
		t.Fatalf("bare host should default to :11434, got %q", ollama.BaseURL)
	}
	if cmd == nil {
		t.Fatal("switch should trigger a model reload")
	}
}

func TestNewAppAppliesSavedBaseURL(t *testing.T) {
	stashBaseURL(t)
	testhome.Set(t, t.TempDir())
	t.Setenv("PRETTYLAMA_BASE_URL", "")
	t.Setenv("OLLAMA_HOST", "")

	if err := storage.SaveConfig(&storage.Config{BaseURL: "http://saved-host:1234"}); err != nil {
		t.Fatal(err)
	}
	ollama.BaseURL = "http://placeholder:1"

	NewApp()

	if ollama.BaseURL != "http://saved-host:1234" {
		t.Errorf("BaseURL = %q, want saved config value", ollama.BaseURL)
	}
}

func TestNewAppEnvOverridesSavedBaseURL(t *testing.T) {
	stashBaseURL(t)
	testhome.Set(t, t.TempDir())
	t.Setenv("PRETTYLAMA_BASE_URL", "")
	t.Setenv("OLLAMA_HOST", "env-host:5555")

	if err := storage.SaveConfig(&storage.Config{BaseURL: "http://saved-host:1234"}); err != nil {
		t.Fatal(err)
	}
	ollama.BaseURL = "http://placeholder:1"

	NewApp()

	if ollama.BaseURL != "http://placeholder:1" {
		t.Errorf("env var should win over saved config, got %q", ollama.BaseURL)
	}
}

func TestRemoteInCommandListAndHelp(t *testing.T) {
	found := false
	for _, c := range slashCommands {
		if c == "/remote" {
			found = true
		}
	}
	if !found {
		t.Error("/remote missing from slashCommands")
	}

	a := newTestApp(t)
	a.state = stateChatting
	a.showHelp = true
	if view := stripANSI(a.View()); !strings.Contains(view, "/remote") {
		t.Error("help panel missing /remote")
	}
}

func TestRemoteTabCompletion(t *testing.T) {
	a := searchChatApp(t)

	a.input.SetValue("/rem")
	a.Update(tea.KeyMsg{Type: tea.KeyTab})

	if a.input.Value() != "/remote " {
		t.Errorf("tab completion = %q, want %q", a.input.Value(), "/remote ")
	}
}

func TestErrorScreenLetsUserSwitchHost(t *testing.T) {
	stashBaseURL(t)
	ts := tagsTestServer(t, []ollama.Model{{Name: "llama3.2:latest", Size: 2019393189}})
	ollama.BaseURL = "http://bad-host:1" // unreachable

	a := newTestApp(t)

	// startup model discovery fails against the unreachable server
	a.Update(modelListMsg{err: errors.New("failed to connect to ollama: dial tcp: lookup bad-host")})
	if a.state != stateError || !a.errorConn {
		t.Fatalf("state = %v errorConn = %v, want connection error screen", a.state, a.errorConn)
	}

	// the user types a new host on the error screen and presses enter
	a.input.SetValue(ts.URL)
	_, cmd := a.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if ollama.BaseURL != ts.URL {
		t.Fatalf("BaseURL = %q, want switched host %q", ollama.BaseURL, ts.URL)
	}
	if a.state != stateLoading || cmd == nil {
		t.Fatalf("state = %v cmd = %v, want model reload after switch", a.state, cmd)
	}

	// the reload now succeeds against the new server
	msg := cmd().(modelListMsg)
	if msg.err != nil {
		t.Fatalf("model list failed after switch: %v", msg.err)
	}
	a.Update(msg)
	if a.state != stateModelPicker {
		t.Fatalf("state = %v, want model picker after successful reload", a.state)
	}

	cfg, err := storage.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BaseURL != ts.URL {
		t.Errorf("config base_url = %q, want switched host", cfg.BaseURL)
	}
}

func TestErrorScreenRemoteReset(t *testing.T) {
	stashBaseURL(t)
	tagsTestServer(t, nil)

	a := newTestApp(t)
	a.state = stateError
	a.errorConn = true
	ollama.BaseURL = "http://bad-host:1"

	a.input.SetValue("/remote reset")
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if ollama.BaseURL != "http://localhost:11434" {
		t.Fatalf("BaseURL = %q, want default after reset", ollama.BaseURL)
	}
	if a.state != stateLoading {
		t.Fatalf("state = %v, want reload after reset", a.state)
	}

	cfg, err := storage.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BaseURL != "" {
		t.Errorf("config base_url = %q, want cleared", cfg.BaseURL)
	}
}

func TestErrorScreenInvalidHostStaysPut(t *testing.T) {
	stashBaseURL(t)
	a := newTestApp(t)
	a.state = stateError
	a.errorConn = true
	a.errorMsg = "failed to connect to ollama"
	before := ollama.BaseURL

	a.input.SetValue("/remote foo bar")
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if ollama.BaseURL != before {
		t.Errorf("invalid address must not change BaseURL")
	}
	if a.state != stateError || !a.errorConn {
		t.Fatalf("state = %v errorConn = %v, want to stay on error screen", a.state, a.errorConn)
	}
	if !strings.Contains(a.errorMsg, "invalid address") {
		t.Errorf("error message should explain the bad address: %q", a.errorMsg)
	}
}

func TestErrorScreenShowsCurrentServerOnNoArg(t *testing.T) {
	stashBaseURL(t)
	a := newTestApp(t)
	a.state = stateError
	a.errorConn = true

	a.input.SetValue("/remote")
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if a.state != stateError || !a.errorConn {
		t.Fatalf("state = %v errorConn = %v, want to stay on error screen", a.state, a.errorConn)
	}
	if !strings.Contains(a.errorMsg, ollama.BaseURL) || !strings.Contains(a.errorMsg, "Usage") {
		t.Errorf("error message should show current server and usage: %q", a.errorMsg)
	}
}

func TestErrorScreenDismissesToPicker(t *testing.T) {
	stashBaseURL(t)
	a := newTestApp(t)
	a.state = stateError
	a.errorConn = true
	a.errorMsg = "failed to connect"
	a.input.SetValue("junk text")

	a.Update(tea.KeyMsg{Type: tea.KeyEsc})

	if a.state != stateModelPicker || a.errorConn || a.errorMsg != "" {
		t.Fatalf("state = %v errorConn = %v errorMsg = %q, want clean picker",
			a.state, a.errorConn, a.errorMsg)
	}
	if a.input.Value() != "" {
		t.Errorf("input = %q, want cleared on dismiss", a.input.Value())
	}
}

func TestPlainErrorScreenKeepsDismissOnly(t *testing.T) {
	stashBaseURL(t)
	a := newTestApp(t)
	a.state = stateChatting
	before := ollama.BaseURL

	a.Update(saveDoneMsg{err: errors.New("disk full")})
	if a.state != stateError || a.errorConn {
		t.Fatalf("state = %v errorConn = %v, want plain error screen", a.state, a.errorConn)
	}

	// typing is not captured on a plain error screen; enter just dismisses
	a.input.SetValue("192.168.1.50")
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if a.state != stateModelPicker {
		t.Fatalf("state = %v, want picker after dismiss", a.state)
	}
	if ollama.BaseURL == "http://192.168.1.50:11434" {
		t.Error("plain error screen must not accept a host")
	}
	if ollama.BaseURL != before {
		t.Errorf("BaseURL = %q, want unchanged", ollama.BaseURL)
	}
}

func TestModelPickerRunsRemoteCommand(t *testing.T) {
	stashBaseURL(t)
	ts := tagsTestServer(t, nil)
	ollama.BaseURL = "http://placeholder:1" // so the switch isn't a no-op

	a := newTestApp(t)
	a.state = stateModelPicker
	a.searchInput = "/remote " + ts.URL

	_, cmd := a.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if ollama.BaseURL != ts.URL {
		t.Fatalf("BaseURL = %q, want %q", ollama.BaseURL, ts.URL)
	}
	if a.state != stateLoading || cmd == nil {
		t.Fatalf("state = %v cmd = %v, want model reload after switch", a.state, cmd)
	}
	if a.searchInput != "" {
		t.Errorf("searchInput = %q, want cleared after running the command", a.searchInput)
	}
}

func TestPickerEnterStillSelectsModel(t *testing.T) {
	a := newTestApp(t)
	a.state = stateModelPicker
	a.models = []ollama.Model{{Name: "llama3.2:latest", Size: 2019393189}}
	a.searchInput = "llama"
	a.filterModels()

	a.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if a.state != stateChatting || a.chatModel != "llama3.2" {
		t.Fatalf("state = %v model = %q, want normal model selection",
			a.state, a.chatModel)
	}
}

func TestErrorScreenRendersHostPrompt(t *testing.T) {
	stashBaseURL(t)
	a := newTestApp(t)
	a.state = stateError
	a.errorConn = true
	a.errorMsg = "failed to connect to ollama"

	view := stripANSI(a.View())
	if !strings.Contains(view, ollama.BaseURL) {
		t.Error("error screen should show the current server address")
	}
	if !strings.Contains(view, "new host") || !strings.Contains(view, "/remote") {
		t.Error("connection error screen should prompt for a new host")
	}

	a.errorConn = false
	view = stripANSI(a.View())
	if strings.Contains(view, "new host") {
		t.Error("plain error screen should not prompt for a host")
	}
	if !strings.Contains(view, "press enter or esc to go back") {
		t.Error("plain error screen should keep the dismiss hint")
	}
}
