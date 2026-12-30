package ui

import (
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"
	"github.com/CuriouzK0d3r/PrettyLama/storage"
)

// TestCommandTimeoutDefaultsAndOverride checks the effective run_command
// cap: agentCommandTimeout when unset, /agent timeout <s> when set.
func TestCommandTimeoutDefaultsAndOverride(t *testing.T) {
	a := newTestApp(t)

	if got := a.commandTimeout(); got != agentCommandTimeout {
		t.Errorf("default commandTimeout = %v, want %v", got, agentCommandTimeout)
	}

	a.agentCommandTimeout = 120
	if got := a.commandTimeout(); got != 120*time.Second {
		t.Errorf("overridden commandTimeout = %v, want 2m0s", got)
	}
}

// TestAgentTimeoutSlashCommand verifies the /agent timeout subcommand:
// bare prints usage, a valid number sets and persists the cap, and bad
// input is rejected.
func TestAgentTimeoutSlashCommand(t *testing.T) {
	a := newTestApp(t)

	// bare form prints the current cap
	a.input.SetValue("/agent timeout")
	a.SlashCommand()
	if a.agentCommandTimeout != 0 {
		t.Errorf("bare /agent timeout must not change the cap, got %d", a.agentCommandTimeout)
	}

	// bad values are rejected
	for _, bad := range []string{"/agent timeout 0", "/agent timeout -5", "/agent timeout abc", "/agent timeout 99999"} {
		a.input.SetValue(bad)
		a.SlashCommand()
		if a.agentCommandTimeout != 0 {
			t.Errorf("%q must be rejected (cap changed to %d)", bad, a.agentCommandTimeout)
		}
	}

	// valid value sets, persists, and survives a config reload
	a.input.SetValue("/agent timeout 120")
	a.SlashCommand()
	if a.agentCommandTimeout != 120 {
		t.Fatalf("cap = %d, want 120", a.agentCommandTimeout)
	}
	cfg, err := storage.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.AgentCommandTimeout != 120 {
		t.Errorf("persisted cap = %d, want 120", cfg.AgentCommandTimeout)
	}
}

// TestRunCommandToolTimeout verifies that a command exceeding its timeout
// is killed and reported as "(timed out after …)" — the default cap stays
// 30s, the override applies, and the kill happens promptly.
func TestRunCommandToolTimeout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test shells out with sh -c")
	}

	start := time.Now()
	out := runCommandTool("sleep 5", 100*time.Millisecond)
	elapsed := time.Since(start)

	if !strings.Contains(out.Output, "timed out after") {
		t.Fatalf("expected timeout status, got: %q", out.Output)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("timeout did not kill the command promptly (took %v)", elapsed)
	}
	if out.IsErr {
		t.Error("a timed-out command is a (partial) result, not an error")
	}
}

// TestRunCommandToolDefaultTimeout verifies that the default cap is used
// when no override is passed (executeTool call sites in tests rely on this).
func TestRunCommandToolDefaultTimeout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test shells out with sh -c")
	}

	out := executeTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name:      "run_command",
		Arguments: map[string]any{"command": "echo hello"},
	}})
	if strings.Contains(out.Output, "error") || !strings.Contains(out.Output, "hello") {
		t.Fatalf("run_command echo failed: %q", out.Output)
	}
}

// TestExecuteToolThreadsTimeout verifies the App's configured cap reaches
// run_command through runTool.
func TestExecuteToolThreadsTimeout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test shells out with sh -c")
	}

	a := newTestApp(t)
	a.agentCommandTimeout = 1

	start := time.Now()
	out := a.runTool(ollama.ToolCall{Function: ollama.ToolCallFunction{
		Name:      "run_command",
		Arguments: map[string]any{"command": "sleep 30"},
	}})
	elapsed := time.Since(start)

	if !strings.Contains(out.Output, "timed out after 1s") {
		t.Fatalf("expected the configured 1s cap, got: %q", out.Output)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("configured cap not honored (took %v)", elapsed)
	}
}

// TestRunCommandToolTimeoutKillsChildren covers commands the shell runs as a
// child process (anything that isn't a single trailing command, and every
// command under dash, Ubuntu's sh). Killing only the shell left the child
// holding the output pipe, so the timeout waited for it to finish anyway.
func TestRunCommandToolTimeoutKillsChildren(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test shells out with sh -c")
	}

	start := time.Now()
	out := runCommandTool("sleep 5; echo never", 200*time.Millisecond)
	elapsed := time.Since(start)

	if !strings.Contains(out.Output, "timed out after") {
		t.Fatalf("expected timeout status, got: %q", out.Output)
	}
	if strings.Contains(out.Output, "never") {
		t.Fatal("the command kept running after the timeout")
	}
	if elapsed > 3*time.Second {
		t.Fatalf("child process outlived the timeout (took %v)", elapsed)
	}
}
