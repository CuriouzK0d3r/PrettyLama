package ui

import (
	"os"
	"strings"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"
	"github.com/CuriouzK0d3r/PrettyLama/storage"

	tea "github.com/charmbracelet/bubbletea"
)

// /apikey manages the Ollama web-search key: <key> persists it to
// ~/.prettylama/config.json (the OLLAMA_API_KEY environment variable keeps
// priority when set — the same precedence /remote uses for the server), a
// bare call reports whether a key is configured (never its value), and
// clear/remove deletes it from the config.

const apiKeyUsage = "Usage: /apikey <key> — saves the web-search key to config.json (OLLAMA_API_KEY still wins when set) · /apikey status · /apikey clear removes it."

// apiKeySanity rejects keys containing quotes, whitespace or control
// characters so nothing can smuggle extra JSON or shell content into
// config.json. The value itself is never displayed anywhere.
func apiKeySanity(key string) bool {
	if key == "" {
		return false
	}
	return !strings.ContainsAny(key, "\"'` \t\n\r")
}

func (a *App) cmdApiKey(args []string) tea.Cmd {
	a.input.SetValue("")

	switch strings.ToLower(strings.Join(args, " ")) {
	case "":
		// status only — the key value is never revealed
		switch {
		case strings.TrimSpace(os.Getenv("OLLAMA_API_KEY")) != "":
			a.addSystemMessage("Web search key: set via the OLLAMA_API_KEY environment variable (it overrides any saved key).")
		case a.cfg != nil && a.cfg.APIKey != "":
			a.addSystemMessage("Web search key: saved in ~/.prettylama/config.json (an OLLAMA_API_KEY environment variable would override it).")
		default:
			a.addSystemMessage("No web search key configured — create a free key at ollama.com/settings/keys, then /apikey <key> (or export OLLAMA_API_KEY).")
		}
		return tea.Batch()

	case "clear", "remove", "reset":
		if a.cfg != nil {
			a.cfg.APIKey = ""
		}
		if strings.TrimSpace(os.Getenv("OLLAMA_API_KEY")) == "" {
			ollama.APIKey = ""
		}
		a.persistConfig()
		a.addSystemMessage("Saved web search key removed from config.json. An OLLAMA_API_KEY environment variable still applies when set.")
		return tea.Batch()
	}

	key := strings.TrimSpace(strings.Join(args, " "))
	if !apiKeySanity(key) {
		a.addSystemMessage("⚠ That does not look like an API key — paste the key without quotes or spaces. " + apiKeyUsage)
		return tea.Batch()
	}

	if a.cfg == nil {
		a.cfg = &storage.Config{}
	}
	a.cfg.APIKey = key
	a.persistConfig()

	if strings.TrimSpace(os.Getenv("OLLAMA_API_KEY")) == "" {
		ollama.APIKey = key
		a.addSystemMessage("Web search key saved to ~/.prettylama/config.json — /search is ready. (An OLLAMA_API_KEY environment variable would override it.)")
	} else {
		a.addSystemMessage("Web search key saved to ~/.prettylama/config.json — but OLLAMA_API_KEY is set and keeps priority for this session.")
	}
	return tea.Batch()
}
