package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/CuriouzK0d3r/PrettyLama/internal/testhome"
	"github.com/CuriouzK0d3r/PrettyLama/ollama"
	"github.com/CuriouzK0d3r/PrettyLama/version"
)

func runArgs(t *testing.T, stdin string, piped bool, args ...string) (int, string, string) {
	t.Helper()
	testhome.Set(t, t.TempDir())
	var out, errOut strings.Builder
	code := run(args, strings.NewReader(stdin), piped, &out, &errOut)
	return code, out.String(), errOut.String()
}

func stubTUI(t *testing.T) *string {
	t.Helper()
	got := new(string)
	*got = "<not started>"
	orig := runTUI
	runTUI = func(model string) error { *got = model; return nil }
	t.Cleanup(func() { runTUI = orig })
	return got
}

func fakeOllama(t *testing.T, reply string, gotBody *map[string]any) {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if gotBody != nil {
			_ = json.Unmarshal(b, gotBody)
		}
		c, _ := json.Marshal(reply)
		fmt.Fprintf(w, `{"message":{"role":"assistant","content":%s},"done":false}`+"\n", c)
		fmt.Fprintln(w, `{"message":{"role":"assistant","content":""},"done":true}`)
	}))
	t.Cleanup(ts.Close)
	orig := ollama.BaseURL
	ollama.BaseURL = ts.URL
	t.Cleanup(func() { ollama.BaseURL = orig })
}

func TestVersionAndHelp(t *testing.T) {
	code, out, _ := runArgs(t, "", false, "--version")
	if code != 0 || out != "prettylama "+version.Version+"\n" {
		t.Errorf("--version: code=%d out=%q", code, out)
	}
	code, out, _ = runArgs(t, "", false, "-h")
	if code != 0 || !strings.Contains(out, "Usage:") || !strings.Contains(out, "--model") {
		t.Errorf("-h: code=%d out=%q", code, out)
	}
}

func TestBadArguments(t *testing.T) {
	stubTUI(t)
	for _, args := range [][]string{{"--nope"}, {"hello"}, {"--host", "not a host"}, {"--system", "x"}} {
		if code, _, errOut := runArgs(t, "", false, args...); code != 2 || errOut == "" {
			t.Errorf("%v: code=%d stderr=%q, want usage error", args, code, errOut)
		}
	}
}

func TestNoArgumentsStartsTUIWithModel(t *testing.T) {
	got := stubTUI(t)
	if code, _, _ := runArgs(t, "", false); code != 0 || *got != "" {
		t.Errorf("bare run: code=%d model=%q", code, *got)
	}
	if code, _, _ := runArgs(t, "", false, "-m", "qwen3"); code != 0 || *got != "qwen3" {
		t.Errorf("-m: code=%d model=%q", code, *got)
	}
}

func TestPromptAnswersOnce(t *testing.T) {
	got := stubTUI(t)
	var body map[string]any
	fakeOllama(t, "4", &body)

	code, out, errOut := runArgs(t, "", false, "-m", "llama3.2", "-p", "2+2?")
	if code != 0 || out != "4\n" {
		t.Fatalf("code=%d out=%q stderr=%q", code, out, errOut)
	}
	if *got != "<not started>" {
		t.Error("-p must not start the TUI")
	}
	if body["model"] != "llama3.2" {
		t.Errorf("model = %v", body["model"])
	}
}

func TestPipedInputIsSentWithInstruction(t *testing.T) {
	stubTUI(t)
	var body map[string]any
	fakeOllama(t, "looks good", &body)

	code, out, errOut := runArgs(t, "+added line\n", true, "-m", "m", "-p", "review")
	if code != 0 || out != "looks good\n" {
		t.Fatalf("code=%d out=%q stderr=%q", code, out, errOut)
	}
	msgs, _ := body["messages"].([]any)
	last, _ := msgs[len(msgs)-1].(map[string]any)
	if c, _ := last["content"].(string); !strings.Contains(c, "review") || !strings.Contains(c, "+added line") {
		t.Errorf("user message = %q, want instruction plus piped input", c)
	}
}

func TestPromptWithoutModelExplainsWhatToDo(t *testing.T) {
	stubTUI(t)
	code, _, errOut := runArgs(t, "", false, "-p", "hi")
	if code != 1 || !strings.Contains(errOut, "--model") {
		t.Errorf("code=%d stderr=%q, want a hint to pass --model", code, errOut)
	}
}

func TestHostFlagSetsServer(t *testing.T) {
	stubTUI(t)
	orig := ollama.BaseURL
	t.Cleanup(func() { ollama.BaseURL = orig })
	t.Setenv("PRETTYLAMA_BASE_URL", "")

	if code, _, _ := runArgs(t, "", false, "--host", "10.0.0.5"); code != 0 {
		t.Fatalf("code=%d", code)
	}
	if ollama.BaseURL != "http://10.0.0.5:11434" {
		t.Errorf("BaseURL = %q", ollama.BaseURL)
	}
}

func TestIsInputMode(t *testing.T) {
	cases := []struct {
		name string
		mode os.FileMode
		want bool
	}{
		{"pipe", os.ModeNamedPipe, true},
		{"redirected file", 0o644, true},
		{"terminal", os.ModeDevice | os.ModeCharDevice, false},
		{"socket (never-closing stdin)", os.ModeSocket, false},
		{"/dev/null", os.ModeDevice | os.ModeCharDevice | 0o666, false},
	}
	for _, c := range cases {
		if got := isInputMode(c.mode); got != c.want {
			t.Errorf("%s: isInputMode = %v, want %v", c.name, got, c.want)
		}
	}
}
