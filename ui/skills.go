package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"
	"github.com/CuriouzK0d3r/PrettyLama/storage"
)

// Skill is one discoverable instruction package: a markdown file living in
// ~/.prettylama/skills (global) or .prettylama/skills under the project
// PrettyLama was launched from (project wins on a name clash). The filename
// stem is always the name — a frontmatter name: key is ignored by design, so
// there is no mismatch failure mode.
type Skill struct {
	Name        string
	Description string
	Path        string
	Source      string // "global" or "project"
	Body        string
}

// agentSkillMaxBytes caps how much of a skill body is loaded, mirroring
// agentReadLimit so a bloated file can't flood the context. Longer bodies
// are truncated, not rejected.
const agentSkillMaxBytes = 32 * 1024

// skillTruncateNote is appended to bodies cut at agentSkillMaxBytes.
const skillTruncateNote = "\n[… skill truncated at 32 KiB]"

// skillNameRe whitelists skill names: stems outside it are skipped during
// discovery so "bad name.md" or ".md" never become commands.
var skillNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]*$`)

// discoverSkills scans the global and project skill roots in that order,
// building a map keyed by name so a same-named project skill replaces the
// global one. Results are sorted by name; an empty (never nil) slice is
// returned when nothing is found. Project discovery never creates
// directories.
func discoverSkills() []Skill {
	type root struct {
		dir    string
		source string
	}
	var roots []root
	if dir, err := storage.SkillsDir(); err == nil {
		roots = append(roots, root{dir, "global"})
	}
	if wd, err := os.Getwd(); err == nil {
		roots = append(roots, root{filepath.Join(wd, ".prettylama", "skills"), "project"})
	}

	found := map[string]Skill{}
	for _, r := range roots {
		entries, err := os.ReadDir(r.dir)
		if err != nil {
			continue // missing or unreadable root: skip silently
		}
		for _, e := range entries {
			if e.IsDir() || filepath.Ext(e.Name()) != ".md" {
				continue
			}
			name := strings.TrimSuffix(e.Name(), ".md")
			if !skillNameRe.MatchString(name) {
				continue
			}
			info, err := e.Info()
			if err != nil || !info.Mode().IsRegular() {
				continue // only regular files
			}
			path := filepath.Join(r.dir, e.Name())
			raw, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			desc, body := splitSkillFrontmatter(string(raw))
			found[name] = Skill{
				Name:        name,
				Description: desc,
				Path:        path,
				Source:      r.source,
				Body:        truncateSkillBody(body),
			}
		}
	}

	names := make([]string, 0, len(found))
	for n := range found {
		names = append(names, n)
	}
	sort.Strings(names)
	skills := make([]Skill, 0, len(names))
	for _, n := range names {
		skills = append(skills, found[n])
	}
	return skills
}

// truncateSkillBody caps a body at agentSkillMaxBytes, trimming any split
// multi-byte rune before appending the truncation note.
func truncateSkillBody(body string) string {
	if len(body) <= agentSkillMaxBytes {
		return body
	}
	cut := body[:agentSkillMaxBytes]
	for len(cut) > 0 && !utf8.ValidString(cut) {
		cut = cut[:len(cut)-1]
	}
	return cut + skillTruncateNote
}

// splitSkillFrontmatter splits an optional `---
// key: value
// ---` header off a skill file. Only the flat `description:` key is used;
// the body is everything after the closing fence with leading blank lines
// trimmed. A file without frontmatter — or with an unterminated opening
// fence — is treated as pure body with an empty description.
func splitSkillFrontmatter(raw string) (description, body string) {
	lines := strings.Split(raw, "\n")
	if strings.TrimSuffix(lines[0], "\r") != "---" {
		return "", trimLeadingBlankLines(raw)
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimSuffix(lines[i], "\r") != "---" {
			continue
		}
		for _, l := range lines[1:i] {
			k, v, ok := strings.Cut(strings.TrimSuffix(l, "\r"), ":")
			if !ok || strings.TrimSpace(k) != "description" {
				continue
			}
			description = strings.TrimSpace(v)
		}
		return description, trimLeadingBlankLines(strings.Join(lines[i+1:], "\n"))
	}
	return "", trimLeadingBlankLines(raw)
}

// trimLeadingBlankLines drops whitespace-only lines from the start of s so
// a body begins at real content.
func trimLeadingBlankLines(s string) string {
	for {
		nl := strings.IndexByte(s, '\n')
		if nl == -1 {
			if strings.TrimSpace(s) == "" {
				return ""
			}
			return s
		}
		if strings.TrimSpace(s[:nl]) != "" {
			return s
		}
		s = s[nl+1:]
	}
}

// skillContent is the exact text injected into the API conversation and
// returned by the load_skill tool.
func skillContent(s Skill) string {
	return "# Skill: " + s.Name + "\n\n" + s.Body
}

// skillCatalog renders the one catalog line appended to the agent system
// prompt, or "" when no skills exist.
func skillCatalog(skills []Skill) string {
	if len(skills) == 0 {
		return ""
	}
	parts := make([]string, 0, len(skills))
	for _, s := range skills {
		if s.Description == "" {
			parts = append(parts, s.Name)
			continue
		}
		parts = append(parts, s.Name+" ("+s.Description+")")
	}
	return "\n- Skills available via load_skill: " + strings.Join(parts, ", ")
}

// refreshSkills re-scans the skill roots into the app cache.
func (a *App) refreshSkills() {
	a.skills = discoverSkills()
}

// lookupSkill finds a cached skill by exact name. Missing entries (a file
// deleted mid-session) report false so callers skip silently.
func (a *App) lookupSkill(name string) (Skill, bool) {
	for _, s := range a.skills {
		if s.Name == name {
			return s, true
		}
	}
	return Skill{}, false
}

// cmdSkill runs the /skill command: bare or "list" shows the catalog and
// active set, "off" deactivates everything, any other word activates that
// skill (case-insensitive, deduped).
func (a *App) cmdSkill(args []string) tea.Cmd {
	a.refreshSkills()
	a.input.SetValue("")
	sub := strings.ToLower(strings.Join(args, " "))

	switch {
	case sub == "" || sub == "list":
		text := a.skillListText()
		a.echoSystem(text)
	case sub == "off":
		a.activeSkills = nil
		a.echoSystem("Skills cleared.")
	default:
		s, ok := a.findSkill(sub)
		switch {
		case !ok:
			avail := "none"
			if len(a.skills) > 0 {
				names := make([]string, len(a.skills))
				for i, sk := range a.skills {
					names[i] = sk.Name
				}
				avail = strings.Join(names, ", ")
			}
			a.echoSystem(fmt.Sprintf("No skill %q. Available: %s", sub, avail))
		case a.skillActive(s.Name):
			a.echoSystem(fmt.Sprintf("Skill %s is already active.", s.Name))
		default:
			a.activeSkills = append(a.activeSkills, s.Name)
			a.echoSystem(fmt.Sprintf("Skill loaded: %s\nActive skills: %s",
				s.Name, strings.Join(a.activeSkills, ", ")))
		}
	}
	a.refreshChatView()
	return tea.Batch()
}

// skillListText renders the /skill listing: one line per skill, the active
// set, and the drop-in hint.
func (a *App) skillListText() string {
	var b strings.Builder
	if len(a.skills) == 0 {
		b.WriteString("No skills found.\n")
	}
	for _, s := range a.skills {
		b.WriteString("`" + s.Name + "`")
		if s.Description != "" {
			b.WriteString(" — " + s.Description)
		}
		b.WriteString(" (" + s.Source + ")\n")
	}
	if len(a.activeSkills) == 0 {
		b.WriteString("No active skills.\n")
	} else {
		b.WriteString("Active skills: " + strings.Join(a.activeSkills, ", ") + "\n")
	}
	b.WriteString("Add skills as ~/.prettylama/skills/<name>.md or .prettylama/skills/<name>.md in this project.")
	return b.String()
}

// findSkill matches a name case-insensitively against the cached skills.
func (a *App) findSkill(name string) (Skill, bool) {
	for _, s := range a.skills {
		if strings.EqualFold(s.Name, name) {
			return s, true
		}
	}
	return Skill{}, false
}

// skillActive reports whether name is already in the active set.
func (a *App) skillActive(name string) bool {
	for _, n := range a.activeSkills {
		if strings.EqualFold(n, name) {
			return true
		}
	}
	return false
}

// echoSystem appends a system note to the transcript.
func (a *App) echoSystem(text string) {
	a.messages = append(a.messages, ChatMessage{
		Role:    "system",
		Content: text,
		Time:    time.Now(),
	})
}

// activeSkillMessages builds the system messages for the currently active
// skills, in activation order. Skills whose file disappeared are skipped.
func (a *App) activeSkillMessages() []ollama.Message {
	msgs := make([]ollama.Message, 0, len(a.activeSkills))
	for _, name := range a.activeSkills {
		s, ok := a.lookupSkill(name)
		if !ok {
			continue
		}
		msgs = append(msgs, ollama.Message{Role: "system", Content: skillContent(s)})
	}
	return msgs
}

// loadSkillResult backs the read-only load_skill agent tool. It re-runs
// discovery fresh (picking up newly added files) and stays App-free so
// executeTool keeps its plain-function signature.
func loadSkillResult(name string) toolResult {
	skills := discoverSkills()
	for _, s := range skills {
		if strings.EqualFold(s.Name, name) {
			return okResult(skillContent(s))
		}
	}
	avail := "none"
	if len(skills) > 0 {
		names := make([]string, len(skills))
		for i, s := range skills {
			names[i] = s.Name
		}
		avail = strings.Join(names, ", ")
	}
	return errResult("error: no skill %q. Available: %s", name, avail)
}
