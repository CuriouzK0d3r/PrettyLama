package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"
)

// agentTools is the coding-agent toolkit. Read-only tools run automatically;
// mutating tools (write_file, edit_file, run_command) pause for user approval
// before executing (see toolNeedsApproval and the approval flow in
// approval.go).
var agentTools = buildAgentTools()

func buildAgentTools() []ollama.Tool {
	fn := func(name, desc string, props map[string]any, required ...string) ollama.Tool {
		p := map[string]any{"type": "object", "properties": props}
		if len(required) > 0 {
			reqs := make([]any, len(required))
			for i, r := range required {
				reqs[i] = r
			}
			p["required"] = reqs
		}
		return ollama.Tool{
			Type: "function",
			Function: ollama.ToolFunction{
				Name:        name,
				Description: desc,
				Parameters:  p,
			},
		}
	}

	return []ollama.Tool{
		fn("read_file",
			"Read a text file, optionally a slice of lines. Returns the file content. Use offset/limit (1-based line numbers) for large files.",
			map[string]any{
				"path":   strProp("Path to the file to read"),
				"offset": intProp("First line to return (1-based, optional)"),
				"limit":  intProp("Number of lines to return (optional)"),
			},
			"path"),
		fn("list_files",
			"List the files and directories in a directory. Defaults to the current working directory when no path is given.",
			map[string]any{
				"path": strProp("Directory path to list (optional, defaults to .)"),
			}),
		fn("grep_files",
			"Search file contents with a regular expression across the project tree. Returns matching lines as path:line:text. Skips hidden files, binaries and dependency directories.",
			map[string]any{
				"pattern":     strProp("Regular expression to search for"),
				"path":        strProp("Directory to search (optional, defaults to .)"),
				"include":     strProp("Only search files whose name matches this glob, e.g. *.go (optional)"),
				"max_results": intProp("Maximum number of matching lines to return (optional, default 50)"),
			},
			"pattern"),
		fn("glob",
			"Find files by wildcard pattern relative to the working directory. * matches within one path segment, ** spans directories. Example: **/*_test.go",
			map[string]any{
				"pattern": strProp("Glob pattern, e.g. src/**/*.go"),
				"path":    strProp("Directory to search in (optional, defaults to .)"),
			},
			"pattern"),
		fn("file_info",
			"Get metadata (size, type, modification time) for a file or directory.",
			map[string]any{
				"path": strProp("Path to inspect"),
			},
			"path"),
		fn("load_skill",
			"Load the full instructions of a named skill from the catalog in your system prompt. Call this before following a skill's workflow.",
			map[string]any{
				"name": strProp("Skill name from the catalog"),
			},
			"name"),
		fn("git_status",
			"Show the working tree status of the project's git repository in short format.",
			map[string]any{}),
		fn("git_diff",
			"Show unstaged changes in the project's git repository.",
			map[string]any{}),
		fn("git_diff_staged",
			"Show staged-but-uncommitted changes (like git diff --cached).",
			map[string]any{}),
		fn("git_log",
			"Show the last 20 commits of the project's git repository (hash, author, date, subject).",
			map[string]any{}),
		fn("git_show",
			"Show one commit's metadata and full diff. ref must be a commit hash, branch or tag name (NOT a range, option or free-form argument). Example ref: a1b2c3d or HEAD~1 or main.",
			map[string]any{
				"ref": strProp("Commit hash, branch or tag to show"),
			},
			"ref"),
		fn("git_branch",
			"List local and remote branches, marking the current one with *.",
			map[string]any{}),
		fn("web_search",
			"Search the web for current information. Requires an Ollama API key (OLLAMA_API_KEY or /apikey). Use fetch_url to read a specific page's full text.",
			map[string]any{
				"query":       strProp("Search query"),
				"max_results": intProp("Maximum number of results (optional, 1-10)"),
			},
			"query"),
		fn("fetch_url",
			"Fetch a public web page and return its text content (HTML stripped, capped). Do not use for files in this project — use read_file.",
			map[string]any{
				"url": strProp("URL to fetch (http or https)"),
			},
			"url"),
		fn("write_file",
			"Create or replace a file with the given content. Refuses to silently overwrite an existing file that differs — read it and use edit_file instead. The user must approve this call.",
			map[string]any{
				"path":    strProp("File path to write"),
				"content": strProp("Full content to write to the file"),
			},
			"path", "content"),
		fn("edit_file",
			"Replace an exact, unique snippet in a file. old_string must appear exactly once — include surrounding context to disambiguate. The user must approve this call.",
			map[string]any{
				"path":       strProp("File to edit"),
				"old_string": strProp("Exact text to replace (must match exactly once)"),
				"new_string": strProp("Replacement text"),
			},
			"path", "old_string", "new_string"),
		fn("git_add",
			"Stage files for the next commit. Accepts one or more paths (relative to the working directory; use '.' for everything). The user must approve this call.",
			map[string]any{
				"paths": map[string]any{
					"type":     "array",
					"items":    map[string]any{"type": "string"},
					"minItems": float64(1),
				},
			},
			"paths"),
		fn("git_commit",
			"Commit the currently STAGED changes with a concise message (no paths — stage first with git_add). The user must approve this call.",
			map[string]any{
				"message": strProp("Commit message (first line = summary, keep it short)"),
			},
			"message"),
		fn("git_push",
			"Push the current branch to a remote (default: origin and the branch's upstream). The user must approve this call.",
			map[string]any{
				"remote": strProp("Remote name (optional, default origin)"),
				"branch": strProp("Branch to push (optional, defaults to the current branch)"),
			}),
		fn("todo_write",
			"Replace the current plan checklist. One item per step; set done:true on an item when that step is finished. Call this whenever the plan changes.",
			map[string]any{
				"items": map[string]any{
					"type":     "array",
					"items":    map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}, "done": map[string]any{"type": "boolean"}}},
					"required": []any{"items"},
				},
			},
			"items"),
		fn("run_command",
			"Run a shell command in the project working directory and return its combined output (30s timeout). The user must approve this call.",
			map[string]any{
				"command": strProp("Shell command to run"),
			},
			"command"),
	}
}

// toolResult carries a tool's outcome into the transcript. Output text is
// what the model sees; IsErr marks failures (rendering keeps them dimmed
// like before — errors are text so the model can react instead of the
// tool call hard-failing).
type toolResult struct {
	Output string
	IsErr  bool
}

// agentMaxRounds is the default cap on consecutive tool round-trips in a
// single agent run; override per session with /agent rounds <n>. A stuck or
// loopy model can't run forever, and the user can press esc to abort sooner.
const agentMaxRounds = 8

// agentReadLimit caps how much of a file read_file returns in one gulp,
// mirroring the inline attachment limit so huge files don't flood the
// context. Larger files can still be read in slices via offset/limit.
const agentReadLimit = 32 * 1024

// Context budget for tool results replayed to the API. The most recent
// agentToolRoundsKept tool rounds are sent verbatim; older tool results
// collapse to a one-line stub. Regardless of age every tool result is
// capped at agentToolResultAPICap bytes (middle cut) when built into API
// payloads — the on-screen transcript keeps full text.
const (
	agentToolRoundsKept    = 2
	agentToolResultAPICap  = 8192
	agentToolResultHeadCut = 6000
	agentToolResultTailCut = 2000
)

// elideToolContent collapses one tool result for API replay. Old results
// (keep=false) shrink to a stub; oversized kept results lose their middle.
// todo_write output is the model's only view of its plan, so it is never
// elided.
func elideToolContent(content, name string, keep bool) string {
	if name == "todo_write" {
		return content
	}
	if !keep {
		return "[previous " + name + " result elided to save context]"
	}
	if len(content) <= agentToolResultAPICap {
		return content
	}
	return content[:agentToolResultHeadCut] +
		"\n…[" + strconv.Itoa(len(content)-agentToolResultHeadCut-agentToolResultTailCut) + " bytes elided]…\n" +
		content[len(content)-agentToolResultTailCut:]
}

// mutatingAgentTools must be approved by the user before they run.
var mutatingAgentTools = map[string]bool{
	"write_file":  true,
	"edit_file":   true,
	"run_command": true,
	"todo_write":  true,
	"git_add":     true,
	"git_commit":  true,
	"git_push":    true,
}

// agentGrepFileLimit is the largest file grep_files will scan; bigger files
// are assumed to be data dumps rather than source.
const agentGrepFileLimit = 1 << 20

// agentCommandTimeout bounds run_command; agentCommandOutputLimit caps the
// combined output returned to the model.
const (
	agentCommandTimeout     = 30 * time.Second
	agentCommandOutputLimit = 8 * 1024
	agentDiffOutputLimit    = 16 * 1024
	agentGrepMaxLine        = 200
	agentGrepDefaultMax     = 50
	agentGrepHardMax        = 200
	agentGlobMaxResults     = 200
	agentWalkMaxEntries     = 20000
	agentWalkMaxDepth       = 10
)

// fileSnapshot records a file's content before a mutating tool changed it so
// /agent undo can revert the write.
type fileSnapshot struct {
	path    string
	before  []byte
	existed bool
}

// executeTool runs a single model-requested tool call. Read-only tools run
// automatically; failures are returned as text so the model can react
// instead of the call erroring out.
func executeTool(tc ollama.ToolCall, timeout ...time.Duration) toolResult {
	args, _ := tc.Function.Arguments.(map[string]any)
	switch tc.Function.Name {
	case "read_file":
		return readFileTool(
			argString(args, "path"),
			argInt(args, "offset", 0),
			argInt(args, "limit", 0),
		)
	case "list_files":
		path := argString(args, "path")
		if path == "" {
			path = "."
		}
		return listFilesTool(path)
	case "grep_files":
		return grepFilesTool(
			argString(args, "pattern"),
			argString(args, "path"),
			argString(args, "include"),
			argInt(args, "max_results", agentGrepDefaultMax),
		)
	case "glob":
		return globTool(argString(args, "pattern"), argString(args, "path"))
	case "file_info":
		return fileInfoTool(argString(args, "path"))
	case "load_skill":
		return loadSkillResult(argString(args, "name"))
	case "git_status":
		return gitTool([]string{"status", "--short"})
	case "git_diff":
		return gitTool([]string{"diff"})
	case "git_diff_staged":
		return gitTool([]string{"diff", "--cached"})
	case "git_log":
		return gitTool([]string{"log", "--pretty=format:%h %an %ad %s", "--date=short", "-n", "20"})
	case "git_show":
		return gitShowTool(argString(args, "ref"))
	case "git_branch":
		return gitTool([]string{"branch", "-a"})
	case "git_add":
		paths, _ := args["paths"].([]any)
		var pths []string
		for _, p := range paths {
			if s, ok := p.(string); ok {
				pths = append(pths, s)
			}
		}
		return gitAddTool(pths)
	case "git_commit":
		return gitCommitTool(argString(args, "message"))
	case "git_push":
		return gitPushTool(argString(args, "remote"), argString(args, "branch"))
	case "web_search":
		return webSearchTool(argString(args, "query"), argInt(args, "max_results", 5))
	case "fetch_url":
		return fetchURLTool(argString(args, "url"))
	case "write_file":
		return writeFileTool(argString(args, "path"), argString(args, "content"))
	case "edit_file":
		return editFileTool(argString(args, "path"), argString(args, "old_string"), argString(args, "new_string"))
	case "run_command":
		return runCommandTool(argString(args, "command"), timeout...)
	default:
		return errResult("error: unknown tool %q", tc.Function.Name)
	}
}

func errResult(format string, a ...any) toolResult {
	return toolResult{Output: fmt.Sprintf(format, a...), IsErr: true}
}

func okResult(s string) toolResult { return toolResult{Output: s} }

func argString(args map[string]any, key string) string {
	v, _ := args[key].(string)
	return v
}

func argInt(args map[string]any, key string, def int) int {
	switch v := args[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return n
		}
	}
	return def
}

func strProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

func intProp(desc string) map[string]any {
	return map[string]any{"type": "integer", "description": desc}
}

// ---- path jail + approval classification ------------------------------------

// resolveAgentPath joins a model-supplied path to the process working
// directory and rejects escaping above it — including via symlinks — to keep
// the agent scoped to the project it was launched in.
func resolveAgentPath(path string) (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	// Getwd may return a logical path that still contains symlinks (macOS
	// /var → /private/var); resolve it so the comparison below uses the
	// same physical form EvalSymlinks produces for the target path.
	if real, lerr := filepath.EvalSymlinks(wd); lerr == nil {
		wd = real
	}
	clean := filepath.Clean(path)
	if filepath.IsAbs(clean) {
		return "", fmt.Errorf("path %q is outside the working directory", path)
	}
	full := filepath.Join(wd, clean)

	// Resolve symlinks along the longest existing prefix so a link that
	// points outside the project can't smuggle reads/writes past the jail —
	// even when the rest of the path doesn't exist yet (write_file creates
	// missing directories, so "outlink/new/dir/file" must still be caught).
	resolved, err := resolveExistingPrefix(full)
	if err != nil {
		return "", fmt.Errorf("path %q: %v", path, err)
	}
	if resolved != wd && !strings.HasPrefix(resolved, wd+string(filepath.Separator)) {
		return "", fmt.Errorf("path %q is outside the working directory", path)
	}
	return full, nil
}

// resolveExistingPrefix returns p with every symlink resolved in its longest
// existing prefix, and the components that don't exist yet appended
// unchanged. A component that exists but can't be resolved — a dangling or
// looping symlink — is an error: writing through it would create its target
// wherever it points.
func resolveExistingPrefix(p string) (string, error) {
	var rest []string
	cur := p
	for {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(append([]string{r}, rest...)...), nil
		}
		if _, err := os.Lstat(cur); err == nil {
			return "", fmt.Errorf("%s is a broken or looping symlink", filepath.Base(cur))
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p, nil
		}
		rest = append([]string{filepath.Base(cur)}, rest...)
		cur = parent
	}
}

// toolNeedsApproval reports whether a tool call must be confirmed by the user
// before it runs, according to the session's approval policy and any tools
// the user has already allowed for this session. "always" means the user
// pre-approved everything for this session, so no prompt appears.
func (a *App) toolNeedsApproval(name string) bool {
	if !a.isMutatingTool(name) {
		return false
	}
	if a.sessionAllowed[name] || a.sessionAutoApprove {
		return false
	}
	return a.approvalPolicy == "" || a.approvalPolicy == "ask"
}

// autoApproving reports whether mutating tools currently run without a
// prompt — via [A] for this session or a saved always/never policy. The mode
// bar shows a warning chip while it is true.
func (a *App) autoApproving() bool {
	return a.sessionAutoApprove || a.approvalPolicy == "always" || a.approvalPolicy == "never"
}

// roundCap is the effective tool-round cap for the current run.
func (a *App) roundCap() int {
	if a.agentRoundCap > 0 {
		return a.agentRoundCap
	}
	return agentMaxRounds
}

// commandTimeout is the effective run_command cap for the current run,
// set with /agent timeout <seconds> (agentCommandTimeout when unset).
func (a *App) commandTimeout() time.Duration {
	if a.agentCommandTimeout > 0 {
		return time.Duration(a.agentCommandTimeout) * time.Second
	}
	return agentCommandTimeout
}

// ---- tool-call render helper -------------------------------------------------

// toolCallSummary renders a compact, human-readable label for a tool call,
// e.g. "read_file(path=main.go)".
func toolCallSummary(tc ollama.ToolCall) string {
	args, _ := tc.Function.Arguments.(map[string]any)
	parts := make([]string, 0, len(args))
	for k, v := range args {
		parts = append(parts, fmt.Sprintf("%s=%v", k, v))
	}
	sort.Strings(parts)
	if len(parts) == 0 {
		return tc.Function.Name + "()"
	}
	return tc.Function.Name + "(" + strings.Join(parts, ", ") + ")"
}

// agentSystemPrompt is injected while agent mode is on so the model uses the
// toolkit effectively. Kept short: smaller models waste context on long
// agent sermons.
const agentSystemPrompt = `You are acting as a coding agent inside the user's project directory.
Tools are available. Guidelines:
- Locate code with grep_files or glob before reading whole files; read_file supports offset/limit line ranges.
- Cite concrete paths (and line numbers) in answers.
- Keep tool use focused: a few calls, then answer.
- Maintain the plan with todo_write: one todo per step, update it as you go.
- Mutating tools (write_file, edit_file, run_command) require the user's approval — explain what you intend to change before calling them, and prefer edit_file over whole-file rewrites.`

// agentPrompt is the full agent system message: the fixed agent prompt,
// the plan-mode suffix, and the skill catalog line when any skills exist.
func (a *App) agentPrompt() string {
	prompt := agentSystemPrompt
	if a.planMode {
		prompt += "\n- Plan mode is ON: before mutating anything, write the full step list with todo_write (one todo per step), tell the user the plan, then execute step by step — updating todo_write as each step finishes. The checklist is being saved to a Markdown file for the user."
	}
	return prompt + skillCatalog(a.skills)
}
