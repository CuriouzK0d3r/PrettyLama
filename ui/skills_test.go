package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"
)

// writeSkill drops a skill file at dir/<name>.md, creating dir.
func writeSkill(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDiscoverSkillsProjectOverridesGlobal(t *testing.T) {
	a := newTestApp(t)
	home, _ := os.UserHomeDir()
	t.Chdir(t.TempDir())

	writeSkill(t, filepath.Join(home, ".prettylama", "skills"), "a",
		"---\ndescription: global a\n---\nglobal body\n")
	writeSkill(t, filepath.Join(home, ".prettylama", "skills"), "bad name", "skipped\n")
	if err := os.WriteFile(filepath.Join(home, ".prettylama", "skills", "notes.txt"), []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeSkill(t, filepath.Join(".prettylama", "skills"), "a",
		"---\ndescription: project a\n---\nproject body\n")
	writeSkill(t, filepath.Join(".prettylama", "skills"), "b", "b body\n")

	got := discoverSkills()
	if len(got) != 2 {
		t.Fatalf("expected 2 skills, got %d: %+v", len(got), got)
	}
	aSkill := got[0]
	if aSkill.Name != "a" || aSkill.Source != "project" || aSkill.Body != "project body\n" || aSkill.Description != "project a" {
		t.Errorf("project skill should win: %+v", aSkill)
	}
	if got[1].Name != "b" || got[1].Source != "project" || got[1].Description != "" || got[1].Body != "b body\n" {
		t.Errorf("unexpected second skill: %+v", got[1])
	}
	if len(a.skills) != 0 {
		// discovery is pure; the app cache only changes via refreshSkills
		t.Errorf("discoverSkills must not touch the app cache")
	}
}

func TestSplitSkillFrontmatter(t *testing.T) {
	desc, body := splitSkillFrontmatter("---\ndescription: demo workflow\n---\n\nBody here.\n")
	if desc != "demo workflow" || body != "Body here.\n" {
		t.Errorf("frontmatter: desc=%q body=%q", desc, body)
	}

	desc, body = splitSkillFrontmatter("---\r\ndescription: crlf desc\r\n---\r\nBody CRLF\r\n")
	if desc != "crlf desc" || body != "Body CRLF\r\n" {
		t.Errorf("crlf: desc=%q body=%q", desc, body)
	}

	desc, body = splitSkillFrontmatter("Just body, no header.\n")
	if desc != "" || body != "Just body, no header.\n" {
		t.Errorf("no frontmatter: desc=%q body=%q", desc, body)
	}

	raw := "---\ndescription: lost\nnever closed"
	desc, body = splitSkillFrontmatter(raw)
	if desc != "" || body != raw {
		t.Errorf("unterminated: desc=%q body=%q", desc, body)
	}
}

func TestSkillCommandLifecycle(t *testing.T) {
	a := newTestApp(t)
	t.Chdir(t.TempDir())
	writeSkill(t, filepath.Join(".prettylama", "skills"), "demo",
		"---\ndescription: demo workflow\n---\nAlways answer with a haiku.\n")

	a.cmdSkill([]string{"demo"})
	if len(a.activeSkills) != 1 || a.activeSkills[0] != "demo" {
		t.Fatalf("demo should be active: %v", a.activeSkills)
	}
	last := a.messages[len(a.messages)-1]
	if last.Role != "system" || !strings.Contains(last.Content, "Skill loaded: demo") {
		t.Errorf("transcript should record the load, got: %+v", last)
	}
	payload := apiPayload(a.buildAPIMessages())
	if !strings.Contains(payload, "# Skill: demo") || !strings.Contains(payload, "Always answer with a haiku.") {
		t.Errorf("API payload missing skill content:\n%s", payload)
	}

	// duplicate load: message only, no second entry
	a.cmdSkill([]string{"demo"})
	if len(a.activeSkills) != 1 {
		t.Fatalf("duplicate load changed active set: %v", a.activeSkills)
	}
	if last := a.messages[len(a.messages)-1]; !strings.Contains(last.Content, "Skill demo is already active.") {
		t.Errorf("expected already-active note, got: %q", last.Content)
	}

	// unknown name: error message, no state change
	a.cmdSkill([]string{"nope"})
	if last := a.messages[len(a.messages)-1]; !strings.Contains(last.Content, `No skill "nope"`) ||
		!strings.Contains(last.Content, "Available: demo") {
		t.Errorf("expected miss message, got: %q", last.Content)
	}
	if len(a.activeSkills) != 1 || a.activeSkills[0] != "demo" {
		t.Errorf("miss must not change active set: %v", a.activeSkills)
	}

	// off: clears the active set and the payload
	a.cmdSkill([]string{"off"})
	if len(a.activeSkills) != 0 {
		t.Fatalf("off should clear active skills: %v", a.activeSkills)
	}
	if last := a.messages[len(a.messages)-1]; !strings.Contains(last.Content, "Skills cleared.") {
		t.Errorf("expected cleared note, got: %q", last.Content)
	}
	if payload := apiPayload(a.buildAPIMessages()); strings.Contains(payload, "# Skill: demo") {
		t.Errorf("payload still carries the skill after off:\n%s", payload)
	}
}

// apiPayload joins all API message contents for substring assertions.
func apiPayload(msgs []ollama.Message) string {
	var b strings.Builder
	for _, m := range msgs {
		b.WriteString(m.Role + "\x00" + m.Content + "\n")
	}
	return b.String()
}

func TestSkillCatalogInAgentPrompt(t *testing.T) {
	a := newTestApp(t)
	// created before t.Chdir so it sees no project skills: an empty catalog
	bare := newTestApp(t)
	t.Chdir(t.TempDir())
	writeSkill(t, filepath.Join(".prettylama", "skills"), "demo",
		"---\ndescription: demo workflow\n---\nbody\n")

	a.agentMode = true
	a.refreshSkills()
	if !strings.Contains(a.agentPrompt(), "load_skill") {
		t.Errorf("catalog line missing from agent prompt:\n%s", a.agentPrompt())
	}
	if !strings.Contains(a.agentPrompt(), "demo (demo workflow)") {
		t.Errorf("catalog should list name (description):\n%s", a.agentPrompt())
	}

	bare.agentMode = true
	if strings.Contains(bare.agentPrompt(), "load_skill") {
		t.Errorf("empty catalog must not append the skills line:\n%s", bare.agentPrompt())
	}

	// agent mode off → no agent prompt, no catalog in the payload
	a.agentMode = false
	if payload := apiPayload(a.buildAPIMessages()); strings.Contains(payload, "Skills available via load_skill") {
		t.Errorf("payload carries a catalog while agent mode is off:\n%s", payload)
	}
}

func TestExecuteToolLoadSkill(t *testing.T) {
	newTestApp(t) // HOME isolation; executeTool itself stays App-free
	t.Chdir(t.TempDir())
	writeSkill(t, filepath.Join(".prettylama", "skills"), "demo",
		"---\ndescription: demo workflow\n---\nAlways answer with a haiku.\n")

	out := executeTool(ollama.ToolCall{
		Function: ollama.ToolCallFunction{
			Name:      "load_skill",
			Arguments: map[string]any{"name": "demo"},
		},
	})
	if out.IsErr || !strings.Contains(out.Output, "# Skill: demo") || !strings.Contains(out.Output, "Always answer with a haiku.") {
		t.Errorf("load_skill should return the skill body, got: %+v", out)
	}

	out = executeTool(ollama.ToolCall{
		Function: ollama.ToolCallFunction{
			Name:      "load_skill",
			Arguments: map[string]any{"name": "nope"},
		},
	})
	if !out.IsErr || !strings.Contains(out.Output, "demo") {
		t.Errorf("unknown skill should error listing names, got: %+v", out)
	}
}

func TestSkillBodyTruncated(t *testing.T) {
	newTestApp(t)
	home, _ := os.UserHomeDir()
	writeSkill(t, filepath.Join(home, ".prettylama", "skills"), "huge",
		"---\ndescription: big\n---\n"+strings.Repeat("x", 40*1024))

	got := discoverSkills()
	if len(got) != 1 {
		t.Fatalf("expected 1 skill, got %d", len(got))
	}
	if !strings.Contains(got[0].Body, "… skill truncated at 32 KiB") {
		t.Error("oversized skill missing truncation marker")
	}
	if len(got[0].Body) > 32*1024+len(skillTruncateNote) {
		t.Errorf("body not capped: %d bytes", len(got[0].Body))
	}
}

func TestSkillInSlashCommandList(t *testing.T) {
	for _, cmd := range []string{"/skill", "/skills"} {
		found := false
		for _, c := range slashCommands {
			if c == cmd {
				found = true
			}
		}
		if !found {
			t.Errorf("%s missing from slashCommands", cmd)
		}
	}
}

func TestSkillsCommandListsSkills(t *testing.T) {
	a := newTestApp(t)
	before := len(a.messages)

	a.input.SetValue("/skills")
	a.SlashCommand()

	last := a.messages[len(a.messages)-1]
	if last.Role != "system" || !strings.Contains(last.Content, "No skills found.") ||
		!strings.Contains(last.Content, "No active skills.") {
		t.Errorf("/skills should list the catalog, got: %q", last.Content)
	}
	if len(a.messages) != before+1 {
		t.Errorf("/skills should append exactly one message, got %d new", len(a.messages)-before)
	}
	if len(a.activeSkills) != 0 {
		t.Errorf("/skills must not activate anything: %v", a.activeSkills)
	}
}
