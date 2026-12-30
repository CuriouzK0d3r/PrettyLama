package storage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"
)

// DefaultHistoryLimit caps how many saved sessions are kept when the user
// has not configured history_limit.
const DefaultHistoryLimit = 20

// SessionTitleMax bounds the length of a derived session title.
const SessionTitleMax = 64

type Session struct {
	ID        string           `json:"id"`
	Model     string           `json:"model"`
	Title     string           `json:"title,omitempty"`
	Pinned    bool             `json:"pinned,omitempty"`
	CreatedAt time.Time        `json:"created_at"`
	UpdatedAt time.Time        `json:"updated_at"`
	Messages  []ollama.Message `json:"messages"`
}

type History struct {
	Sessions []Session `json:"sessions"`
	LastUsed string    `json:"last_used"`
}

func getDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".prettylama")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	return dir, nil
}

func getPath() (string, error) {
	dir, err := getDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "history.json"), nil
}

func LoadHistory() (*History, error) {
	path, err := getPath()
	if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &History{Sessions: []Session{}}, nil
		}
		return nil, err
	}

	var h History
	if err := json.Unmarshal(data, &h); err != nil {
		return &History{Sessions: []Session{}}, nil
	}
	return &h, nil
}

func SaveHistory(h *History) error {
	path, err := getPath()
	if err != nil {
		return err
	}

	data, err := json.MarshalIndent(h, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal history: %w", err)
	}

	// Write to a temp file and rename for atomicity so an interrupted write
	// can never leave a corrupt history.json behind.
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// DeriveSessionTitle builds a short, human-readable title from the first
// user message so saved sessions are recognizable without opening them.
// Returns "" when the transcript has no usable text.
func DeriveSessionTitle(msgs []ollama.Message) string {
	for _, m := range msgs {
		if m.Role == "user" {
			return shortTitle(m.Content)
		}
	}
	for _, m := range msgs {
		if title := shortTitle(m.Content); title != "" {
			return title
		}
	}
	return ""
}

// shortTitle collapses whitespace and truncates to SessionTitleMax runes,
// appending an ellipsis when the text was cut.
func shortTitle(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return ""
	}
	if r := []rune(s); len(r) > SessionTitleMax {
		return strings.TrimSpace(string(r[:SessionTitleMax])) + "…"
	}
	return s
}

// SaveSession appends a session to history.json. A missing title is derived
// from the first user message; at most DefaultHistoryLimit sessions are kept
// (pinned ones survive the trim).
func SaveSession(model string, messages []ollama.Message, title string) error {
	return SaveSessionWithLimit(model, messages, title, 0)
}

// SaveSessionWithLimit is SaveSession with an explicit history cap; limit
// <= 0 falls back to DefaultHistoryLimit.
func SaveSessionWithLimit(model string, messages []ollama.Message, title string, limit int) error {
	h, err := LoadHistory()
	if err != nil {
		return err
	}

	if strings.TrimSpace(title) == "" {
		title = DeriveSessionTitle(messages)
	}

	sessionID := newSessionID(h, time.Now())
	h.Sessions = append(h.Sessions, Session{
		ID:        sessionID,
		Model:     model,
		Title:     title,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
		Messages:  messages,
	})

	trimSessions(h, limit)

	h.LastUsed = model
	return SaveHistory(h)
}

// trimSessions keeps the most recent sessions up to limit; pinned sessions
// are always kept and do not count against the limit.
func trimSessions(h *History, limit int) {
	if limit <= 0 {
		limit = DefaultHistoryLimit
	}
	if len(h.Sessions) <= limit {
		return
	}
	kept := make([]Session, 0, len(h.Sessions))
	unpinned := 0
	for i := len(h.Sessions) - 1; i >= 0; i-- {
		s := h.Sessions[i]
		if s.Pinned || unpinned < limit {
			kept = append(kept, s)
			if !s.Pinned {
				unpinned++
			}
		}
	}
	for i, j := 0, len(kept)-1; i < j; i, j = i+1, j-1 {
		kept[i], kept[j] = kept[j], kept[i]
	}
	h.Sessions = kept
}

// SetSessionPinned pins or unpins a saved session (pinned sessions survive
// the history trim). It is a no-op when the ID is not present.
func SetSessionPinned(id string, pinned bool) error {
	h, err := LoadHistory()
	if err != nil {
		return err
	}
	for i := range h.Sessions {
		if h.Sessions[i].ID == id {
			h.Sessions[i].Pinned = pinned
			return SaveHistory(h)
		}
	}
	return nil
}

// DeleteSession removes a saved session by ID. It is a no-op if the ID is
// not present.
func DeleteSession(id string) error {
	h, err := LoadHistory()
	if err != nil {
		return err
	}

	idx := -1
	for i, s := range h.Sessions {
		if s.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil
	}

	h.Sessions = append(h.Sessions[:idx], h.Sessions[idx+1:]...)
	return SaveHistory(h)
}

// newSessionID returns an ID no saved session uses yet. IDs are decimal
// timestamps: nanoseconds for new sessions (older saves used whole seconds,
// so two saves in the same second used to collide and pin/delete could hit
// the wrong one). A clock that doesn't advance between saves, as on some
// Windows timers, is handled by counting up past any taken value.
func newSessionID(h *History, now time.Time) string {
	taken := make(map[string]bool, len(h.Sessions))
	for _, s := range h.Sessions {
		taken[s.ID] = true
	}
	n := now.UnixNano()
	for taken[strconv.FormatInt(n, 10)] {
		n++
	}
	return strconv.FormatInt(n, 10)
}
