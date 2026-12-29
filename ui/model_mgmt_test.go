package ui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"
)

// modelMgmtServer serves the delete/tags/show/pull endpoints used by
// /delete, /show and /pull tests.
func modelMgmtServer(t *testing.T) *httptest.Server {
	t.Helper()
	orig := ollama.BaseURL
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-ndjson")
		switch r.URL.Path {
		case "/api/pull":
			for _, l := range []string{
				`{"status":"pulling manifest"}`,
				`{"status":"downloading","digest":"d","total":100,"completed":50}`,
				`{"status":"success"}`,
			} {
				w.Write([]byte(l + "\n"))
			}
		case "/api/delete":
			w.WriteHeader(http.StatusOK)
		case "/api/tags":
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{"models": []any{}})
		case "/api/show":
			w.Header().Set("Content-Type", "application/json")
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
	ollama.BaseURL = ts.URL
	t.Cleanup(func() {
		ollama.BaseURL = orig
		ts.Close()
	})
	return ts
}

func lastSystem(a *App) string {
	for i := len(a.messages) - 1; i >= 0; i-- {
		if a.messages[i].Role == "system" {
			return a.messages[i].Content
		}
	}
	return ""
}

func TestSamplingParamCommands(t *testing.T) {
	a := newTestApp(t)
	a.state = stateChatting

	a.input.SetValue("/temp 0.9")
	a.SlashCommand()
	if a.temp != 0.9 {
		t.Fatalf("temp = %v, want 0.9", a.temp)
	}

	a.input.SetValue("/top-p 0.5")
	a.SlashCommand()
	if a.topP != 0.5 {
		t.Fatalf("topP = %v, want 0.5", a.topP)
	}

	a.input.SetValue("/top-k 40")
	a.SlashCommand()
	if a.topK != 40 {
		t.Fatalf("topK = %d, want 40", a.topK)
	}

	a.input.SetValue("/seed 42")
	a.SlashCommand()
	if a.seed != 42 {
		t.Fatalf("seed = %d, want 42", a.seed)
	}

	a.input.SetValue("/num-predict 100")
	a.SlashCommand()
	if a.numPredict != 100 {
		t.Fatalf("numPredict = %d, want 100", a.numPredict)
	}

	a.input.SetValue("/repeat-penalty 1.1")
	a.SlashCommand()
	if a.repeatPenalty != 1.1 {
		t.Fatalf("repeatPenalty = %v, want 1.1", a.repeatPenalty)
	}

	// invalid values are rejected with a usage hint and leave the field
	a.input.SetValue("/temp 9")
	a.SlashCommand()
	if a.temp != 0.9 {
		t.Fatalf("invalid temp changed the stored value to %v", a.temp)
	}
	if !strings.Contains(lastSystem(a), "between 0 and 2") {
		t.Errorf("invalid temp should explain the range, got %q", lastSystem(a))
	}

	// reset restores the server default
	a.input.SetValue("/temp reset")
	a.SlashCommand()
	if a.temp != -1 {
		t.Fatalf("temp after reset = %v, want -1", a.temp)
	}

	// bare /temp lists everything
	a.input.SetValue("/temp")
	a.SlashCommand()
	if !strings.Contains(lastSystem(a), "top-k 40") || !strings.Contains(lastSystem(a), "seed 42") {
		t.Errorf("bare /temp should summarize params, got %q", lastSystem(a))
	}
}

func TestSamplingOptionsFlowIntoRequest(t *testing.T) {
	var chatReq map[string]any
	chatTestServer(t, []string{"ok"}, &chatReq)

	a := newTestApp(t)
	a.chatModel = "llama3.2"
	a.state = stateChatting
	a.temp = 0.9
	a.topP = 0.5
	a.topK = 40
	a.seed = 7
	a.numPredict = 100
	a.repeatPenalty = 1.1

	a.input.SetValue("hello")
	a.sendMessage()
	for i := 0; i < 20 && a.streaming; i++ {
		a.Update(a.waitForStream()())
	}

	opts, ok := chatReq["options"].(map[string]any)
	if !ok {
		t.Fatalf("request missing options: %v", chatReq)
	}
	for k, want := range map[string]float64{
		"temperature": 0.9, "top_p": 0.5, "top_k": 40, "seed": 7,
		"num_predict": 100, "repeat_penalty": 1.1,
	} {
		if got, ok := opts[k].(float64); !ok || got != want {
			t.Errorf("options[%s] = %v, want %v", k, opts[k], want)
		}
	}
}

func TestUsageCommand(t *testing.T) {
	a := newTestApp(t)
	a.state = stateChatting

	a.accumulateUsage(&ollama.Stats{PromptEvalCount: 100, EvalCount: 40})
	a.accumulateUsage(&ollama.Stats{PromptEvalCount: 50, EvalCount: 10})

	a.input.SetValue("/usage")
	a.SlashCommand()
	msg := lastSystem(a)
	if !strings.Contains(msg, "150") || !strings.Contains(msg, "50") || !strings.Contains(msg, "200") {
		t.Errorf("usage summary wrong: %q", msg)
	}

	a.input.SetValue("/usage reset")
	a.SlashCommand()
	if a.usagePrompt != 0 || a.usageEval != 0 {
		t.Errorf("usage reset failed: %d/%d", a.usagePrompt, a.usageEval)
	}
}

func TestDeleteConfirmFlow(t *testing.T) {
	modelMgmtServer(t)
	a := newTestApp(t)
	a.state = stateChatting
	a.models = []ollama.Model{{Name: "llama3.2:latest", Size: 1 << 30}}

	// unknown model is refused without arming
	a.input.SetValue("/delete nope")
	a.SlashCommand()
	if a.deleteConfirm != "" {
		t.Fatal("unknown model must not arm a deletion")
	}
	if !strings.Contains(lastSystem(a), "not in the model list") {
		t.Errorf("expected not-in-list notice, got %q", lastSystem(a))
	}

	// cloud models are refused
	a.models = []ollama.Model{{Name: "cloud-sonnet", Size: 0}}
	a.input.SetValue("/delete cloud-sonnet")
	a.SlashCommand()
	if a.deleteConfirm != "" {
		t.Fatal("cloud model must not arm a deletion")
	}
	if !strings.Contains(lastSystem(a), "cloud model") {
		t.Errorf("expected cloud notice, got %q", lastSystem(a))
	}

	// known local model arms; n cancels
	a.models = []ollama.Model{{Name: "llama3.2", Size: 1 << 30}}
	a.input.SetValue("/delete llama3.2")
	a.SlashCommand()
	if a.deleteConfirm != "llama3.2" {
		t.Fatalf("deleteConfirm = %q, want llama3.2", a.deleteConfirm)
	}
	a.handleChatKeys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n")})
	if a.deleteConfirm != "" {
		t.Fatal("n should cancel the deletion")
	}

	// y runs it: the fake server accepts, the list refreshes
	a.input.SetValue("/delete llama3.2")
	a.SlashCommand()
	cmd := a.handleChatKeys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	if cmd == nil {
		t.Fatal("y should return the delete command")
	}
	a.Update(cmd().(deleteDoneMsg))
	if !strings.Contains(lastSystem(a), "Deleted llama3.2") {
		t.Errorf("expected deletion notice, got %q", lastSystem(a))
	}
}

func TestShowPrintsDetails(t *testing.T) {
	modelMgmtServer(t)
	a := newTestApp(t)
	a.state = stateChatting
	a.chatModel = "llama3.2"

	a.input.SetValue("/show llama3.2")
	cmd := a.SlashCommand()
	if cmd == nil {
		t.Fatal("/show should return a command")
	}
	a.Update(cmd().(showModelMsg))
	msg := lastSystem(a)
	for _, want := range []string{"📦 llama3.2", "llama", "3.2B", "Q4_K_M", "3.2B params"} {
		if !strings.Contains(msg, want) {
			t.Errorf("show output missing %q: %q", want, msg)
		}
	}
}

func TestPullValidationAndProgress(t *testing.T) {
	modelMgmtServer(t)
	a := newTestApp(t)
	a.state = stateChatting

	// bare /pull prints usage
	a.input.SetValue("/pull")
	a.SlashCommand()
	if !strings.Contains(lastSystem(a), "/pull <model>") {
		t.Errorf("bare /pull should print usage, got %q", lastSystem(a))
	}

	// streaming refuses a pull
	a.streaming = true
	a.input.SetValue("/pull llama3.2:3b")
	a.SlashCommand()
	if a.state == statePulling {
		t.Fatal("pull must not start while streaming")
	}
	a.streaming = false

	// valid pull: command starts, events feed the screen, success returns
	a.input.SetValue("/pull llama3.2:3b")
	cmd := a.SlashCommand()
	if cmd == nil {
		t.Fatal("/pull should return a command")
	}
	if a.state != statePulling {
		t.Fatalf("state = %v, want statePulling", a.state)
	}
	for i := 0; i < 10 && a.state == statePulling; i++ {
		a.Update(cmd().(pullEventMsg))
		cmd = a.waitForPull()
	}
	if a.state != stateChatting {
		t.Fatalf("state = %v, want stateChatting after success", a.state)
	}
	if !strings.Contains(lastSystem(a), "Pulled llama3.2:3b") {
		t.Errorf("expected pull success notice, got %q", lastSystem(a))
	}
}

func TestPullEscCancels(t *testing.T) {
	modelMgmtServer(t)
	a := newTestApp(t)
	a.state = stateChatting

	a.input.SetValue("/pull llama3.2:3b")
	a.SlashCommand()
	if a.state != statePulling {
		t.Fatal("pull should have started")
	}
	a.handlePullKeys(tea.KeyMsg{Type: tea.KeyEsc})
	if a.state != stateChatting {
		t.Fatalf("esc should leave statePulling, got %v", a.state)
	}
	if !strings.Contains(lastSystem(a), "Pull canceled") {
		t.Errorf("expected cancel notice, got %q", lastSystem(a))
	}
	// drain the channel so the pull goroutine exits before the fake server
	// teardown restores ollama.BaseURL
	for range a.pullChan {
	}
}

func TestContextGaugeRenders(t *testing.T) {
	a := newTestApp(t)
	a.state = stateChatting
	a.messages = []ChatMessage{
		{Role: "user", Content: strings.Repeat("x", 200000), Time: time.Now()},
		{Role: "assistant", Content: strings.Repeat("y", 200000), Time: time.Now()},
	}
	a.height = 40
	a.width = 100
	gauge := a.contextGauge(CurrentTheme)
	if gauge == "" {
		t.Fatal("context gauge should render with messages present")
	}
	if !strings.Contains(gauge, "ctx") || !strings.Contains(gauge, "▰") {
		t.Errorf("gauge = %q", gauge)
	}
	a.messages = nil
	if got := a.contextGauge(CurrentTheme); got != "" {
		t.Errorf("gauge should be empty with no messages, got %q", got)
	}
}
