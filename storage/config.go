package storage

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/CuriouzK0d3r/PrettyLama/mcp"
)

// Config holds user preferences persisted across runs in ~/.prettylama.
type Config struct {
	Theme        string `json:"theme"`
	LastModel    string `json:"last_model"`
	SearchCount  int    `json:"search_count"`
	SystemPrompt string `json:"system_prompt"`
	BaseURL      string `json:"base_url,omitempty"`
	NoThink      bool   `json:"no_think,omitempty"`

	Voice      string `json:"voice,omitempty"`       // say voice name for voice mode
	VoiceRate  int    `json:"voice_rate,omitempty"`  // speech rate (words per minute)
	VoiceModel string `json:"voice_model,omitempty"` // path to a whisper.cpp ggml model

	AgentMode      bool   `json:"agent_mode,omitempty"`            // restore agent mode on launch
	PlanMode       bool   `json:"agent_plan_mode,omitempty"`       // mirror todo_write plans to a Markdown file
	ApprovalPolicy string `json:"agent_approval_policy,omitempty"` // "ask" (default), "always", "never"
	AgentRounds    int    `json:"agent_rounds,omitempty"`          // tool-round cap per run (default 8)

	AgentCommandTimeout int `json:"agent_command_timeout,omitempty"` // run_command cap in seconds (default 30; 0 = unset)

	// MCPServers are the Model Context Protocol servers the agent connects
	// to (lazily, when agent mode turns on or /mcp reload runs). Keyed by
	// the name used as the tool prefix.
	MCPServers map[string]mcp.ServerConfig `json:"mcp_servers,omitempty"`

	KeepAlive string `json:"keep_alive,omitempty"` // Ollama keep_alive: "" = unset, "0" unload now, "-1" forever, "5m" duration
	NumCtx    int    `json:"num_ctx,omitempty"`    // options.num_ctx context window; 0 = unset (send nothing)

	// Sampling parameters (Ollama request options). Floats use -1 as the
	// "unset" sentinel so 0 (temperature 0 = greedy) stays settable; ints
	// use 0 as unset, which matches the server defaults anyway.
	Temperature   float64 `json:"temperature,omitempty"`    // -1 = unset
	TopP          float64 `json:"top_p,omitempty"`          // -1 = unset
	TopK          int     `json:"top_k,omitempty"`          // 0 = unset
	Seed          int     `json:"seed,omitempty"`           // 0 = unset
	NumPredict    int     `json:"num_predict,omitempty"`    // 0 = unset
	RepeatPenalty float64 `json:"repeat_penalty,omitempty"` // -1 = unset

	AutoCompact *bool `json:"auto_compact,omitempty"` // nil = default on; explicit false disables auto-compact

	HistoryLimit int    `json:"history_limit,omitempty"` // saved-session cap (default 20); pinned sessions never count against it
	APIKey       string `json:"api_key,omitempty"`       // Ollama web-search key (/apikey); the OLLAMA_API_KEY env var wins when set
}

func configPath() (string, error) {
	dir, err := getDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

func LoadConfig() (*Config, error) {
	path, err := configPath()
	if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &Config{}, nil
		}
		return nil, err
	}

	var c Config
	if err := json.Unmarshal(data, &c); err != nil {
		return &Config{}, nil
	}
	return &c, nil
}

func SaveConfig(c *Config) error {
	path, err := configPath()
	if err != nil {
		return err
	}

	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}

	// 0600: the file may hold the web-search API key (api_key), so it stays
	// readable by the owner only
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	os.Chmod(path, 0600)
	return nil
}
