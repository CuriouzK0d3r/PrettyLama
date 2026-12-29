package ui

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/CuriouzK0d3r/PrettyLama/internal/env"
	"github.com/CuriouzK0d3r/PrettyLama/ollama"
	"github.com/CuriouzK0d3r/PrettyLama/storage"

	tea "github.com/charmbracelet/bubbletea"
)

// Slash-command dispatch (SlashCommand) and the /command
// implementations, with their argument parsing and usage strings.

func (a *App) SlashCommand() tea.Cmd {
	text := strings.TrimSpace(a.input.Value())
	if !strings.HasPrefix(text, "/") {
		return nil
	}

	parts := strings.Fields(text)
	if len(parts) == 0 {
		return nil
	}

	cmd := strings.ToLower(parts[0])
	args := parts[1:]

	switch cmd {
	case "/model":
		return a.cmdSwitchModel(args)

	case "/theme":
		return a.cmdSwitchTheme(args)

	case "/search":
		return a.cmdSearch(args)

	case "/file":
		return a.cmdFile(args)

	case "/detach":
		return a.cmdDetach(args)

	case "/remote":
		return a.cmdRemote(args)

	case "/voice":
		return a.cmdVoice(args)

	case "/clear", "/new":
		a.newChat()
		a.input.SetValue("")
		return tea.Batch()

	case "/help":
		a.showHelp = true
		a.modalScroll = 0
		a.input.SetValue("")
		return tea.Batch()

	case "/quit", "/exit":
		a.stopVoiceActivity()
		a.closeMCP()
		return tea.Quit

	case "/save":
		// /save [title] names the session (used for this save and any
		// later resaves of the same conversation)
		if title := strings.Join(args, " "); strings.TrimSpace(title) != "" {
			a.sessionTitle = title
		}
		a.state = stateSaving
		return a.saveChat()

	case "/models":
		a.state = stateModelPicker
		a.searchInput = ""
		a.cursor = 0
		a.filterModels()
		a.input.SetValue("")
		return a.enableMouse()

	case "/system":
		a.systemPrompt = strings.Join(args, " ")
		a.input.SetValue("")
		if a.systemPrompt == "" {
			a.messages = append(a.messages, ChatMessage{
				Role:    "system",
				Content: "System prompt cleared.",
				Time:    time.Now(),
			})
		} else {
			a.messages = append(a.messages, ChatMessage{
				Role:    "system",
				Content: "System prompt set: " + a.systemPrompt,
				Time:    time.Now(),
			})
		}
		a.persistConfig()
		a.refreshChatView()
		return tea.Batch()

	case "/sessions", "/history":
		a.state = stateSessions
		a.sessionCursor = 0
		a.sessionDeleteArmed = false
		a.sessionSearch = false
		a.sessionQuery = ""
		a.modalScroll = 0
		a.input.SetValue("")
		return a.enableMouse()

	case "/copy":
		a.copyLastAssistant()
		return tea.Batch()

	case "/select":
		a.input.SetValue("")
		return a.toggleSelectMode()

	case "/nothink":
		a.noThink = true
		a.input.SetValue("")
		a.persistConfig()
		a.messages = append(a.messages, ChatMessage{
			Role:    "system",
			Content: "Thinking disabled — the model will skip its reasoning phase.",
			Time:    time.Now(),
		})
		a.refreshChatView()
		return tea.Batch()

	case "/ctx":
		a.cmdCtx(args)
		return tea.Batch()

	case "/usage":
		a.cmdUsage(args)
		return tea.Batch()

	case "/pull":
		return a.cmdPull(args)

	case "/delete":
		return a.cmdDelete(args)

	case "/show":
		return a.cmdShow(args)

	case "/ps":
		return a.cmdPs(args)

	case "/version":
		return a.cmdVersion(args)

	case "/mcp":
		return a.cmdMCP(args)

	case "/export":
		return a.cmdExport(args)

	case "/paste":
		return a.cmdPaste(args)

	case "/apikey":
		return a.cmdApiKey(args)

	case "/temp", "/top-p", "/top-k", "/seed", "/num-predict", "/repeat-penalty":
		a.cmdParam(strings.TrimPrefix(parts[0], "/"), args)
		return tea.Batch()

	case "/think":
		a.noThink = false
		a.input.SetValue("")
		a.persistConfig()
		a.messages = append(a.messages, ChatMessage{
			Role:    "system",
			Content: "Thinking enabled — the model may show its reasoning phase.",
			Time:    time.Now(),
		})
		a.refreshChatView()
		return tea.Batch()

	case "/agent":
		return a.cmdAgent(args)

	case "/skill", "/skills":
		return a.cmdSkill(args)

	case "/plan":
		a.cmdPlan(args)
		return tea.Batch()

	case "/compact":
		return a.cmdCompact(args)

	case "/edit":
		a.input.SetValue("")
		return a.editLastMessage()

	default:
		a.messages = append(a.messages, ChatMessage{
			Role:    "system",
			Content: "Unknown command: " + cmd + ". Try /help",
			Time:    time.Now(),
		})
		a.input.SetValue("")
		a.refreshChatView()
		return tea.Batch()
	}
}

// cmdAgent toggles agent mode or runs a subcommand (undo / rounds / policy).
// Bare "/agent" flips it; "/agent on" or "/agent off" set it explicitly.
// While on, the model may call tools to help with coding — read-only ones
// run immediately, mutating ones (write_file, edit_file, run_command) ask
// for approval first.
func (a *App) cmdAgent(args []string) tea.Cmd {
	if handled, cmd := a.cmdAgentExtended(args); handled {
		return cmd
	}
	a.input.SetValue("")
	switch strings.ToLower(strings.Join(args, " ")) {
	case "off", "0", "false":
		a.agentMode = false
		a.sessionAllowed = map[string]bool{}
	case "on", "1", "true":
		a.agentMode = true
	default:
		a.agentMode = !a.agentMode
	}
	if a.agentMode {
		a.refreshSkills()
	}
	text := "Agent mode disabled — the model will chat normally."
	if a.agentMode {
		policy := a.approvalPolicy
		if policy == "" {
			policy = "ask"
		}
		text = "Agent mode enabled — tools: read_file, list_files, grep_files, glob, file_info, git_status/diff/diff_staged/log/show/branch (read-only) plus write_file, edit_file, run_command, todo_write, git_add, git_commit, git_push (each asks for approval — policy: " + policy + "). /agent rounds <n> raises the round cap; /agent timeout <s> raises the run_command cap; /agent undo [all] reverts writes; esc stops a run."
		if a.planMode {
			text += " Plan mode is on — todo_write checklists are saved to ~/.prettylama/saves/ as Markdown."
		}
	}
	a.messages = append(a.messages, ChatMessage{
		Role:    "system",
		Content: text,
		Time:    time.Now(),
	})
	a.refreshChatView()
	if a.agentMode {
		// agent mode turns the MCP servers on; the connection finishes in
		// the background and its tool list joins the next request
		return a.mcpMaybeConnect()
	}
	return tea.Batch()
}

func (a *App) cmdSwitchModel(args []string) tea.Cmd {
	if len(args) == 0 {
		a.state = stateModelPicker
		a.searchInput = ""
		a.cursor = 0
		a.filterModels()
		a.input.SetValue("")
		return tea.Batch()
	}

	query := strings.ToLower(strings.Join(args, " "))
	var bestMatch int = -1

	for i, m := range a.models {
		name := strings.ToLower(ollama.FormatModelName(m.Name))
		if strings.Contains(name, query) {
			bestMatch = i
			if name == query {
				break
			}
		}
	}

	if bestMatch < 0 {
		a.messages = append(a.messages, ChatMessage{
			Role:    "system",
			Content: "No model matching \"" + query + "\" found.",
			Time:    time.Now(),
		})
		a.input.SetValue("")
		a.refreshChatView()
		return tea.Batch()
	}

	a.input.SetValue("")
	return a.selectModel(bestMatch)
}

func (a *App) cmdSwitchTheme(args []string) tea.Cmd {
	if len(args) == 0 {
		a.cycleTheme()
		a.input.SetValue("")
		a.refreshChatView()
		return tea.Batch()
	}

	query := strings.ToLower(strings.Join(args, " "))
	matched := false
	for i, t := range Themes {
		if strings.Contains(strings.ToLower(t.Name), query) {
			SetTheme(i)
			matched = true
			break
		}
	}

	if !matched {
		a.messages = append(a.messages, ChatMessage{
			Role:    "system",
			Content: "No theme matching \"" + query + "\". Available: " + themeNames(),
			Time:    time.Now(),
		})
		a.input.SetValue("")
		a.refreshChatView()
		return tea.Batch()
	}

	a.persistConfig()
	a.messages = append(a.messages, ChatMessage{
		Role:    "system",
		Content: "Theme switched to " + CurrentTheme.Name + ".",
		Time:    time.Now(),
	})
	a.input.SetValue("")
	a.refreshChatView()
	return tea.Batch()
}

const (
	searchCountDefault = 5
	searchCountMax     = 10
)

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// searchResultCount resolves how many results to request:
//  1. a count set with the -n flag (sticky for the session)
//  2. the PRETTYLAMA_SEARCH_RESULTS environment variable
//  3. the default (5)
func (a *App) searchResultCount() int {
	if a.searchCount > 0 {
		return clampInt(a.searchCount, 1, searchCountMax)
	}
	if n, err := strconv.Atoi(env.Get("SEARCH_RESULTS")); err == nil && n > 0 {
		return clampInt(n, 1, searchCountMax)
	}
	return searchCountDefault
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

type searchArgs struct {
	query     string
	count     int
	countSet  bool
	summarize bool
}

// parseSearchArgs parses /search arguments.
// Flags: -s/--summarize (LLM digest after search), -n N/--num N/-nN (result count).
// Anything else is treated as query text.
func parseSearchArgs(args []string) (searchArgs, error) {
	var out searchArgs
	var queryParts []string

	parseCount := func(val, flag string) error {
		n, err := strconv.Atoi(val)
		if err != nil || n < 1 {
			return fmt.Errorf("count must be a number between 1 and %d", searchCountMax)
		}
		out.count = clampInt(n, 1, searchCountMax)
		out.countSet = true
		return nil
	}

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-s" || arg == "--summarize":
			out.summarize = true
		case arg == "-n" || arg == "--num":
			if i+1 >= len(args) {
				return out, fmt.Errorf("missing count after %s", arg)
			}
			i++
			if err := parseCount(args[i], arg); err != nil {
				return out, err
			}
		case strings.HasPrefix(arg, "-n") && isAllDigits(arg[2:]):
			if err := parseCount(arg[2:], arg); err != nil {
				return out, err
			}
		default:
			queryParts = append(queryParts, arg)
		}
	}

	out.query = strings.TrimSpace(strings.Trim(strings.Join(queryParts, " "), "\"'"))
	return out, nil
}

const searchUsage = "Usage: /search [-n N] [-s] <query> — e.g. /search -n 8 -s \"latest go release notes\" (-n: 1-10 results, sticks for the session · -s: summarize with the current model)"

func (a *App) cmdSearch(args []string) tea.Cmd {
	a.input.SetValue("")

	parsed, err := parseSearchArgs(args)
	if err != nil {
		a.addSystemMessage("⚠ " + err.Error() + " — " + searchUsage)
		return nil
	}

	if parsed.query == "" {
		a.addSystemMessage(searchUsage)
		return nil
	}

	if !ollama.HasAPIKey() {
		a.addSystemMessage("Web search needs a free Ollama API key — create one at ollama.com/settings/keys, then either export OLLAMA_API_KEY or run /apikey <key> to save it in config.json")
		return nil
	}

	if parsed.countSet {
		a.searchCount = parsed.count
		a.persistConfig()
	}

	a.showWelcome = false
	a.searching = true
	a.searchQuery = parsed.query
	a.searchSummarize = parsed.summarize
	a.refreshChatView()

	n := a.searchResultCount()
	q := parsed.query
	summarize := parsed.summarize
	return func() tea.Msg {
		results, err := ollama.WebSearch(q, n)
		return searchDoneMsg{query: q, results: results, err: err, summarize: summarize}
	}
}

// cmdFile attaches a file to the next outgoing message. With a path argument
// it reads that file immediately; without one it opens the file browser. The
// path is the remaining argument text (surrounding quotes stripped) so quoted
// paths with spaces work.
func (a *App) cmdFile(args []string) tea.Cmd {
	a.input.SetValue("")

	path := strings.TrimSpace(strings.Trim(strings.Join(args, " "), "\"'"))
	if path == "" {
		return a.openFilePicker()
	}

	a.attachPending(path)
	return nil
}

// cmdDetach removes pending attachments before the message is sent. The
// argument is a 1-based tray number, a (partial) file name, or "all"; with
// no argument it lists what is attached.
func (a *App) cmdDetach(args []string) tea.Cmd {
	a.input.SetValue("")
	a.detachPending(strings.Join(args, " "))
	return tea.Batch()
}

const remoteUsage = "Usage: /remote <host> — switch the Ollama server (e.g. 192.168.1.50, myserver.local:11434, https://ollama.example.com). /remote reset returns to localhost."

// cmdRemote switches the Ollama server, persists the setting, and reloads the
// model list from the new instance.
func (a *App) cmdRemote(args []string) tea.Cmd {
	a.input.SetValue("")

	if len(args) == 0 {
		a.remoteFeedback("Ollama server: " + ollama.BaseURL + " — " + remoteUsage)
		return nil
	}

	if strings.EqualFold(args[0], "reset") {
		prev := ollama.BaseURL
		ollama.BaseURL = ollama.ResolveBaseURL("")
		if a.cfg == nil {
			a.cfg = &storage.Config{}
		}
		a.cfg.BaseURL = ""
		a.persistConfig()
		a.pendingRemoteNotice = fmt.Sprintf("Ollama server reset to %s (was %s)", ollama.BaseURL, prev)
		return a.reloadModels()
	}

	url, err := ollama.ParseBaseURL(strings.Join(args, " "))
	if err != nil {
		a.remoteFeedback("⚠ " + err.Error() + " — " + remoteUsage)
		return nil
	}

	prev := ollama.BaseURL
	if url == prev {
		a.remoteFeedback("Already using " + url)
		return nil
	}

	ollama.BaseURL = url
	if a.cfg == nil {
		a.cfg = &storage.Config{}
	}
	a.cfg.BaseURL = url
	a.persistConfig()

	a.pendingRemoteNotice = fmt.Sprintf("Ollama server switched to %s (was %s)", url, prev)
	if env.Get("BASE_URL") != "" || strings.TrimSpace(os.Getenv("OLLAMA_HOST")) != "" {
		a.pendingRemoteNotice += " — note: PRETTYLAMA_BASE_URL / OLLAMA_HOST overrides this on restart"
	}
	return a.reloadModels()
}

// remoteFeedback surfaces /remote feedback where the user can actually see
// it. In chat that is a system message; from the model picker or the error
// screen (where the transcript is hidden) it becomes the error screen's
// message, so a failed host switch is never silent.
func (a *App) remoteFeedback(text string) {
	if a.state == stateError || a.state == stateModelPicker {
		a.errorMsg = text
		a.errorConn = true
		a.state = stateError
		a.input.Focus()
		return
	}
	a.addSystemMessage(text)
}

// handleErrorKeys drives the error screen. Connection errors double as a host
// prompt: the user can type a bare host (or /remote <host>) and press enter
// to point PrettyLama at another server without restarting. enter/esc on an
// empty line dismisses the error as before.

func (a *App) reloadModels() tea.Cmd {
	a.state = stateLoading
	return a.loadModels
}

// flushRemoteNotice surfaces the pending /remote confirmation once the new
// model list has settled (it would otherwise be cleared by model selection).
func (a *App) flushRemoteNotice() {
	if a.pendingRemoteNotice != "" {
		a.addSystemMessage(a.pendingRemoteNotice)
		a.pendingRemoteNotice = ""
	}
}

const summarizeInstruction = "Summarize the key findings from the web search results above in a concise digest. Group related points as markdown bullets and cite sources inline by result number, e.g. [1], [2]. Be factual — only use what the results say."

func (a *App) startSummarizeStream() tea.Cmd {
	a.summarizing = true
	apiMessages := a.buildAPIMessages()
	apiMessages = append(apiMessages, ollama.Message{
		Role:    "user",
		Content: summarizeInstruction,
	})
	return a.startStream(apiMessages)
}

func (a *App) selectModel(idx int) tea.Cmd {
	a.pickerNotice = ""
	if a.voiceMode {
		a.stopVoiceActivity()
	}
	a.chatModel = ollama.FormatModelName(a.models[idx].Name)
	a.messages = []ChatMessage{}
	a.pending = nil
	a.queue = nil
	a.sessionTitle = ""

	a.showWelcome = true
	a.state = stateChatting
	a.input.Focus()
	a.input.SetValue("")
	a.errorMsg = ""
	a.streaming = false
	a.searching = false
	a.searchQuery = ""
	a.searchSummarize = false
	a.summarizing = false
	a.compacting = false
	a.streamingRaw.Reset()
	a.thinkingRaw.Reset()
	a.streamCancel = nil
	a.historyPos = -1

	a.persistConfig()

	viewportContent := a.renderChatMessages()
	a.setChatContent(viewportContent)
	a.chatView.GotoBottom()

	return a.enableMouse()
}

func (a *App) cmdUsage(args []string) {
	a.input.SetValue("")
	if len(args) > 0 && strings.EqualFold(args[0], "reset") {
		a.usagePrompt = 0
		a.usageEval = 0
		a.addSystemMessage("Usage counters reset.")
		return
	}
	total := a.usagePrompt + a.usageEval
	a.addSystemMessage(fmt.Sprintf("Usage this session: %s prompt tokens · %s output tokens · %s total across %d messages — /usage reset clears.",
		formatTokCount(a.usagePrompt), formatTokCount(a.usageEval), formatTokCount(total), len(a.messages)))
}

// finalizeStreamMessage records the completed reply, accumulates usage and
// resets the streaming state.

const ctxUsage = "Usage: /ctx <n> — context window (0 = unset) · /ctx keep <minutes|0|-1> — how long the model stays loaded (0 = unload now, -1 = forever) · bare /ctx shows current values."

// cmdCtx implements /ctx <n> and /ctx keep <minutes|0|-1>. Bare /ctx prints
// the current values. Both settings persist and flow into every chat request.
func (a *App) cmdCtx(args []string) {
	a.input.SetValue("")

	if len(args) == 0 {
		numCtx := "unset (server default)"
		if a.numCtx > 0 {
			numCtx = fmt.Sprintf("%d", a.numCtx)
		}
		keep := "unset (server default)"
		if a.keepAlive != "" {
			keep = a.keepAlive + "m"
			if a.keepAlive == "0" {
				keep = "unload immediately"
			} else if a.keepAlive == "-1" {
				keep = "forever"
			}
		}
		a.addSystemMessage("num_ctx: " + numCtx + " · keep_alive: " + keep + " — " + ctxUsage)
		return
	}

	if strings.EqualFold(args[0], "keep") {
		if len(args) < 2 {
			a.addSystemMessage("⚠ keep needs a value in minutes (0 = unload now, -1 = forever) — " + ctxUsage)
			return
		}
		minutes, err := strconv.Atoi(args[1])
		if err != nil || minutes < -1 {
			a.addSystemMessage("⚠ " + args[1] + " is not a valid keep value (-1, 0, or minutes) — " + ctxUsage)
			return
		}
		if minutes == 0 {
			a.keepAlive = "0"
		} else {
			a.keepAlive = strconv.Itoa(minutes)
		}
		a.persistConfig()
		switch {
		case minutes < 0:
			a.addSystemMessage("Models now stay loaded forever (keep_alive = -1).")
		case minutes == 0:
			a.addSystemMessage("Models unload immediately after each reply (keep_alive = 0).")
		default:
			a.addSystemMessage(fmt.Sprintf("Models stay loaded %d minutes after a reply (keep_alive = %dm).", minutes, minutes))
		}
		return
	}

	n, err := strconv.Atoi(args[0])
	if err != nil || n < 0 {
		a.addSystemMessage("⚠ " + args[0] + " is not a valid context size — " + ctxUsage)
		return
	}
	a.numCtx = n
	a.persistConfig()
	if n == 0 {
		a.addSystemMessage("num_ctx unset — the server default applies.")
	} else {
		a.addSystemMessage(fmt.Sprintf("num_ctx set to %d tokens.", n))
	}
}

const paramUsage = "/temp <0–2> · /top-p <0–1> · /top-k <n> · /seed <n> · /num-predict <n> · /repeat-penalty <1–2> — bare shows the value, 'reset' restores the server default."

// paramsSummary renders the current sampling settings; a server default is
// shown for everything left unset.
func paramsSummary(a *App) string {
	f := func(v float64) string {
		if v <= 0 {
			return "default"
		}
		return fmt.Sprintf("%.2f", v)
	}
	i := func(v int) string {
		if v <= 0 {
			return "default"
		}
		return strconv.Itoa(v)
	}
	return "temp " + f(a.temp) +
		" · top-p " + f(a.topP) +
		" · top-k " + i(a.topK) +
		" · seed " + i(a.seed) +
		" · num-predict " + i(a.numPredict) +
		" · repeat-penalty " + f(a.repeatPenalty) + " — " + paramUsage
}

// setFloatParam applies a floating-point sampling parameter. val "reset"
// (or empty) returns it to the server default (sentinel -1); anything else
// must parse within [min,max].
func (a *App) setFloatParam(label string, dst *float64, val string, min, max float64) {
	if val == "" || val == "reset" || val == "unset" {
		*dst = -1
		a.persistConfig()
		a.addSystemMessage(label + " reset — the server default applies.")
		return
	}
	v, err := strconv.ParseFloat(val, 64)
	if err != nil || v < min || v > max {
		a.addSystemMessage(fmt.Sprintf("⚠ %s must be a number between %g and %g — %s", label, min, max, paramUsage))
		return
	}
	*dst = v
	a.persistConfig()
	a.addSystemMessage(fmt.Sprintf("%s set to %.2f.", label, v))
}

// setIntParam applies an integer sampling parameter (0 = default).
func (a *App) setIntParam(label string, dst *int, val string, min, max int) {
	if val == "" || val == "reset" || val == "unset" {
		*dst = 0
		a.persistConfig()
		a.addSystemMessage(label + " reset — the server default applies.")
		return
	}
	n, err := strconv.Atoi(val)
	if err != nil || n < min || n > max {
		a.addSystemMessage(fmt.Sprintf("⚠ %s must be a whole number between %d and %d — %s", label, min, max, paramUsage))
		return
	}
	*dst = n
	a.persistConfig()
	a.addSystemMessage(fmt.Sprintf("%s set to %d.", label, n))
}

// cmdParam implements /temp, /top-p, /top-k, /seed, /num-predict and
// /repeat-penalty. param is the bare command (e.g. "temp"); bare forms
// (no value) print the full summary.
func (a *App) cmdParam(param string, args []string) {
	a.input.SetValue("")
	name := strings.ToLower(strings.TrimSpace(param))
	val := ""
	if len(args) > 0 {
		val = strings.TrimSpace(args[0])
	}
	if val == "" {
		a.addSystemMessage(paramsSummary(a))
		return
	}
	switch name {
	case "temp", "temperature":
		a.setFloatParam("temperature", &a.temp, val, 0, 2)
	case "top-p", "topp", "top_p":
		a.setFloatParam("top-p", &a.topP, val, 0, 1)
	case "repeat-penalty", "repeat_penalty":
		a.setFloatParam("repeat-penalty", &a.repeatPenalty, val, 0, 2)
	case "top-k", "topk", "top_k":
		a.setIntParam("top-k", &a.topK, val, 0, 100_000)
	case "seed":
		a.setIntParam("seed", &a.seed, val, 0, 1<<60)
	case "num-predict", "numpredict", "num_predict":
		a.setIntParam("num-predict", &a.numPredict, val, 0, 1<<30)
	default:
		a.addSystemMessage("⚠ unknown parameter " + name + " — " + paramUsage)
	}
}
