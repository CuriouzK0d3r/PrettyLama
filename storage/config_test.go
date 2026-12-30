package storage

import (
	"testing"

	"github.com/CuriouzK0d3r/PrettyLama/internal/testhome"
	"github.com/CuriouzK0d3r/PrettyLama/mcp"
	"github.com/CuriouzK0d3r/PrettyLama/ollama"
)

func TestConfigRoundTrip(t *testing.T) {
	testhome.Set(t, t.TempDir())

	c := &Config{Theme: "Sunset", LastModel: "llama3.2", SearchCount: 7, SystemPrompt: "be brief", NoThink: true,
		Voice: "Samantha", VoiceRate: 190, VoiceModel: "/models/ggml-small.bin"}
	if err := SaveConfig(c); err != nil {
		t.Fatalf("save: %v", err)
	}

	got, err := LoadConfig()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got.Theme != "Sunset" || got.LastModel != "llama3.2" || got.SearchCount != 7 || got.SystemPrompt != "be brief" || !got.NoThink {
		t.Errorf("round trip mismatch: %+v", got)
	}
	if got.Voice != "Samantha" || got.VoiceRate != 190 || got.VoiceModel != "/models/ggml-small.bin" {
		t.Errorf("voice fields lost in round trip: %+v", got)
	}
}

func TestConfigMCPRoundTrip(t *testing.T) {
	testhome.Set(t, t.TempDir())

	c := &Config{MCPServers: map[string]mcp.ServerConfig{
		"notes": {
			Command: "npx",
			Args:    []string{"-y", "@modelcontextprotocol/server-everything"},
			Env:     map[string]string{"TOKEN": "secret"},
			Dir:     "/tmp/work",
		},
	}}
	if err := SaveConfig(c); err != nil {
		t.Fatalf("save: %v", err)
	}

	got, err := LoadConfig()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	srv, ok := got.MCPServers["notes"]
	if !ok {
		t.Fatalf("mcp server lost in round trip: %+v", got.MCPServers)
	}
	if srv.Command != "npx" || len(srv.Args) != 2 || srv.Env["TOKEN"] != "secret" || srv.Dir != "/tmp/work" {
		t.Errorf("mcp server mismatch: %+v", srv)
	}
}

func TestLoadConfigMissing(t *testing.T) {
	testhome.Set(t, t.TempDir())

	c, err := LoadConfig()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if c.Theme != "" || c.LastModel != "" || c.SearchCount != 0 || c.SystemPrompt != "" {
		t.Errorf("expected empty config, got %+v", c)
	}
}

func TestSaveAndDeleteSession(t *testing.T) {
	testhome.Set(t, t.TempDir())

	if err := SaveSession("llama3.2", []ollama.Message{{Role: "user", Content: "hi"}}, ""); err != nil {
		t.Fatalf("save: %v", err)
	}

	h, err := LoadHistory()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(h.Sessions) != 1 {
		t.Fatalf("expected 1 session, got %d", len(h.Sessions))
	}
	// a missing title derives from the first user message
	if h.Sessions[0].Title != "hi" {
		t.Errorf("derived title = %q, want %q", h.Sessions[0].Title, "hi")
	}

	if err := DeleteSession(h.Sessions[0].ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	h2, _ := LoadHistory()
	if len(h2.Sessions) != 0 {
		t.Errorf("expected 0 sessions after delete, got %d", len(h2.Sessions))
	}
}
