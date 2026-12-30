package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"
	"github.com/CuriouzK0d3r/PrettyLama/storage"

	tea "github.com/charmbracelet/bubbletea"
)

func loadTestConfig(t *testing.T) *storage.Config {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(homeDir(t), ".prettylama", "config.json"))
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	var c storage.Config
	if err := json.Unmarshal(data, &c); err != nil {
		t.Fatalf("parse config: %v", err)
	}
	return &c
}

func homeDir(t *testing.T) string {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	return home
}

func resetKeyForTest(t *testing.T) {
	t.Helper()
	orig := ollama.APIKey
	ollama.APIKey = ""
	t.Setenv("OLLAMA_API_KEY", "")
	t.Cleanup(func() { ollama.APIKey = orig })
}

func TestApiKeyCommandSavesToConfig(t *testing.T) {
	resetKeyForTest(t)
	a := searchChatApp(t)

	a.input.SetValue("/apikey sk-test-123")
	a.SlashCommand()

	if ollama.APIKey != "sk-test-123" {
		t.Errorf("ollama.APIKey = %q, want the saved key", ollama.APIKey)
	}
	cfg := loadTestConfig(t)
	if cfg.APIKey != "sk-test-123" {
		t.Errorf("config api_key = %q, want the saved key", cfg.APIKey)
	}
	if msg := lastSystem(a); !strings.Contains(msg, "saved") {
		t.Errorf("expected a save confirmation, got %q", msg)
	}
	// config.json holds a secret now: owner-only permissions
	info, err := os.Stat(filepath.Join(homeDir(t), ".prettylama", "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	// Windows has no Unix permission bits (Go reports 0666 for writable
	// files); access there follows the user profile's ACLs.
	if perm := info.Mode().Perm(); runtime.GOOS != "windows" && perm != 0600 {
		t.Errorf("config.json perms = %o, want 600", perm)
	}
}

func TestApiKeyStatusNeverRevealsValue(t *testing.T) {
	resetKeyForTest(t)
	a := searchChatApp(t)

	a.input.SetValue("/apikey sk-test-123")
	a.SlashCommand()

	// bare /apikey reports status without the value
	a.input.SetValue("/apikey")
	a.SlashCommand()
	msg := lastSystem(a)
	if strings.Contains(msg, "sk-test-123") {
		t.Errorf("status must not reveal the key, got %q", msg)
	}
	if !strings.Contains(msg, "saved in") {
		t.Errorf("expected the saved-status note, got %q", msg)
	}

	// the environment variable still wins and is reported first
	t.Setenv("OLLAMA_API_KEY", "env-key")
	a.input.SetValue("/apikey")
	a.SlashCommand()
	msg = lastSystem(a)
	if !strings.Contains(msg, "environment variable") {
		t.Errorf("env var should take priority in the status, got %q", msg)
	}
	if strings.Contains(msg, "sk-test-123") {
		t.Errorf("status must not reveal the key, got %q", msg)
	}

	// with nothing configured at all, status explains how to set one
	t.Setenv("OLLAMA_API_KEY", "")
	ollama.APIKey = ""
	fresh := searchChatApp(t)
	fresh.input.SetValue("/apikey")
	fresh.SlashCommand()
	if msg := lastSystem(fresh); !strings.Contains(msg, "No web search key") {
		t.Errorf("expected the not-configured note, got %q", msg)
	}
}

func TestApiKeyEnvWinsOverCommand(t *testing.T) {
	resetKeyForTest(t)
	t.Setenv("OLLAMA_API_KEY", "env-key")
	a := searchChatApp(t)

	a.input.SetValue("/apikey cfg-key")
	a.SlashCommand()

	// the key is persisted but the env var keeps priority for this session
	cfg := loadTestConfig(t)
	if cfg.APIKey != "cfg-key" {
		t.Errorf("config api_key = %q, want cfg-key", cfg.APIKey)
	}
	if msg := lastSystem(a); !strings.Contains(msg, "keeps priority") {
		t.Errorf("expected the env-priority note, got %q", msg)
	}
	// and WebSearch still uses the env key
	var cap capturedRequest
	searchTestServer(t, 200, nil, &cap)
	if _, err := ollama.WebSearch("q", 5); err != nil {
		t.Fatalf("search with env key: %v", err)
	}
	if cap.auth != "Bearer env-key" {
		t.Errorf("Authorization = %q, want the env key", cap.auth)
	}
}

func TestApiKeyClearRemovesFromConfig(t *testing.T) {
	resetKeyForTest(t)
	a := searchChatApp(t)

	a.input.SetValue("/apikey sk-test-123")
	a.SlashCommand()
	if ollama.APIKey != "sk-test-123" {
		t.Fatalf("key not set")
	}

	a.input.SetValue("/apikey clear")
	a.SlashCommand()
	if ollama.APIKey != "" {
		t.Errorf("key should be cleared, got %q", ollama.APIKey)
	}
	if cfg := loadTestConfig(t); cfg.APIKey != "" {
		t.Errorf("config api_key should be removed, got %q", cfg.APIKey)
	}
	if !ollama.HasAPIKey() {
		// correctly reports no key
		if msg := lastSystem(a); !strings.Contains(msg, "removed") {
			t.Errorf("expected the removal note, got %q", msg)
		}
	}
}

func TestApiKeyLoadedFromConfigAtStartup(t *testing.T) {
	resetKeyForTest(t)

	// config-only key applies when the env var is absent
	if err := storage.SaveConfig(&storage.Config{APIKey: "cfg-only", Theme: "ocean"}); err != nil {
		t.Fatal(err)
	}
	NewApp()
	if ollama.APIKey != "cfg-only" {
		t.Errorf("startup should load the persisted key, got %q", ollama.APIKey)
	}

	// the env var keeps priority over the persisted key
	t.Setenv("OLLAMA_API_KEY", "env-only")
	ollama.APIKey = ""
	NewApp()
	if ollama.APIKey != "" {
		t.Errorf("env var should win at startup, ollama.APIKey = %q", ollama.APIKey)
	}
	// and WebSearch sends the env key even though a config key exists
	var cap capturedRequest
	searchTestServer(t, 200, nil, &cap)
	if _, err := ollama.WebSearch("q", 5); err != nil {
		t.Fatalf("search: %v", err)
	}
	if cap.auth != "Bearer env-only" {
		t.Errorf("Authorization = %q, want the env key", cap.auth)
	}
}

func TestApiKeyRejectsBadInput(t *testing.T) {
	resetKeyForTest(t)
	a := searchChatApp(t)

	a.input.SetValue("/apikey \"quoted key\"")
	a.SlashCommand()
	if ollama.APIKey != "" {
		t.Errorf("malformed key should not be saved, got %q", ollama.APIKey)
	}
	if msg := lastSystem(a); !strings.Contains(msg, "does not look like an API key") {
		t.Errorf("expected the rejection note, got %q", msg)
	}
	// nothing was persisted — no config file should exist yet
	if _, err := os.Stat(filepath.Join(homeDir(t), ".prettylama", "config.json")); !os.IsNotExist(err) {
		t.Errorf("rejected key must not create config.json (err = %v)", err)
	}
}

func TestSearchCommandUsesConfigKey(t *testing.T) {
	resetKeyForTest(t)
	// no env var — a persisted key must be enough for /search to start
	var cap capturedRequest
	searchTestServer(t, 200, cannedResults(), &cap)
	a := searchChatApp(t)
	ollama.APIKey = "cfg-key"

	a.input.SetValue("/search go release notes")
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if !a.searching {
		t.Fatalf("/search should start with the persisted key, notes: %q", lastSystem(a))
	}
}
