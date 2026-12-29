package ui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/CuriouzK0d3r/PrettyLama/internal/env"
	"github.com/CuriouzK0d3r/PrettyLama/ollama"
	"github.com/CuriouzK0d3r/PrettyLama/storage"
	"github.com/CuriouzK0d3r/PrettyLama/voice"

	"github.com/charmbracelet/bubbles/filepicker"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type state int

const (
	stateLoading state = iota
	stateModelPicker
	stateChatting
	stateSaving
	stateSessions
	stateError
	stateFilePicker
	stateToolApproval
	statePulling
)

type ChatMessage struct {
	Role        string
	Content     string
	Time        time.Time
	Results     []ollama.WebSearchResult
	Attachments []ollama.Attachment

	// Agent tool activity. ToolCalls appears on the assistant message that
	// requested a tool; ToolCallID + Name identify a tool result so the UI and
	// the API can pair a result with its originating call.
	ToolCalls  []ollama.ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string            `json:"tool_call_id,omitempty"`
	Name       string            `json:"name,omitempty"`

	// Stats records generation speed for the last completed assistant reply
	// (not persisted across sessions).
	Stats *ollama.Stats `json:"-"`

	// Thinking is a collapsed one-line summary of the model's reasoning
	// phase (live reasoning streams separately; only the summary lands in
	// the transcript so the chat stays scannable).
	Thinking string `json:"thinking,omitempty"`
}

type streamTickMsg struct {
	content   string
	thinking  string
	err       error
	done      bool
	toolCalls []ollama.ToolCall
	stats     *ollama.Stats
}

// toolDoneMsg carries one finished read-only agent tool call back into the
// Update loop. Results arriving out of order are stashed until the head of
// pendingReadOnly completes, so the API history keeps the model's original
// call order.
type toolDoneMsg struct {
	tc     ollama.ToolCall
	result toolResult
}

type modelListMsg struct {
	models []ollama.Model
	err    error
}

type saveDoneMsg struct{ err error }

// psMsg lands the /api/ps loaded-model list for /ps.
type psMsg struct {
	models []ollama.RunningModel
	err    error
}

// serverVersionMsg lands the /api/version reply for /version.
type serverVersionMsg struct {
	version string
	err     error
}

// pasteDoneMsg carries a clipboard image turned into a pending attachment
// (or the reason it could not be read).
type pasteDoneMsg struct {
	att ollama.Attachment
	err error
}

// transcriptSavedMsg reports where /export wrote the chat transcript.
type transcriptSavedMsg struct {
	path string
	err  error
}

type responseSavedMsg struct {
	path string
	err  error
}

// saveButtonHit records where a response's save chip sits in the chat
// viewport content (line range + visible column range — the chip's border
// makes it several lines tall) so a mouse click can be mapped back to the
// message it belongs to.
type saveButtonHit struct {
	msgIdx   int
	line     int // first line of the chip
	lineEnd  int // last line of the chip (inclusive)
	colStart int
	colEnd   int
}

type searchDoneMsg struct {
	query     string
	results   []ollama.WebSearchResult
	err       error
	summarize bool
}

// pullEventMsg streams one /api/pull line into the Update loop; done marks
// the channel closed (after success/error already landed).
type pullEventMsg struct {
	ev   ollama.PullEvent
	done bool
}

// pullLayer tracks one layer's download so the overall bar is the sum of
// all layers rather than the last event seen.
type pullLayer struct {
	total, completed int64
}

// deleteDoneMsg reports the verdict of a /delete call.
type deleteDoneMsg struct {
	name string
	err  error
}

// showModelMsg carries /api/show details for formatting.
type showModelMsg struct {
	name    string
	details ollama.ModelDetails
	err     error
}

// modelsRefreshMsg lands the model list fetched in the background after a
// pull/delete so the picker stays current without leaving the chat.
type modelsRefreshMsg struct {
	models []ollama.Model
	err    error
}

type App struct {
	state       state
	models      []ollama.Model
	filteredIdx []int
	cursor      int
	searchInput string
	chatModel   string
	messages    []ChatMessage
	input       textarea.Model
	chatView    viewport.Model
	spinner     spinner.Model
	filePicker  filepicker.Model
	ready       bool

	streamChan   chan ollama.StreamEvent
	streamingRaw strings.Builder
	streaming    bool
	streamErr    error

	// queue holds follow-up prompts typed while a reply streams; each
	// completed reply automatically sends the next entry (FIFO).
	queue []string

	// streamMsgs snapshots the API payload of the current turn so a dropped
	// connection can resume without rebuilding state; streamRetries counts
	// automatic resume attempts for the current turn; streamStopping marks
	// a user-requested stop (esc) so no retry or queue flush follows it.
	streamMsgs     []ollama.Message
	streamRetries  int
	streamStopping bool

	// resumeAfterCompact marks an auto-compact that runs in the middle of a
	// send: once the summary lands, the original message's reply starts.
	resumeAfterCompact bool

	// agent mode: when enabled the model may call tools (read-only ones run
	// automatically) to act as a coding agent. pendingToolCalls holds the
	// calls requested in the current streamed turn until the turn finishes.
	// agentRounds counts tool round-trips in the current run so a runaway
	// model can be stopped automatically (esc aborts sooner).
	agentMode        bool
	pendingToolCalls []ollama.ToolCall
	agentRounds      int

	// approval gate: mutating tools (write_file, edit_file, run_command)
	// pause for confirmation before running. approvalPolicy is "ask" (every
	// call), "always" (no prompts this session) or "never"; approvalAlways
	// remembers tools the user allowed for the session via [a].
	approvalPolicy string
	sessionAllowed map[string]bool
	// sessionAutoApprove is set by [A] at the approval prompt: every
	// mutating tool runs unprompted until the app exits. Unlike
	// /agent policy always it is never saved, so it can't leak into the
	// next session or another project.
	sessionAutoApprove bool
	// autoApproveArmed is true after a first [A] press; a second [A]
	// confirms, any other key disarms.
	autoApproveArmed     bool
	agentRoundCap        int
	agentCommandTimeout  int // run_command cap in seconds; 0 = agentCommandTimeout default
	approvalQueue        []ollama.ToolCall
	approvalCurrent      *ollama.ToolCall
	approvalDenied       []ollama.ToolCall // deferred results for denied calls
	undoStack            []fileSnapshot
	agentTodos           []agentTodo
	planMode             bool   // todo_write plans are mirrored to a Markdown file
	planFile             string // current plan save path ("" until first write)
	runChanges           []runChange
	runChangesSummarized bool
	lastPreImage         []byte
	lastPreImageExisted  bool

	// MCP servers: remote tool sources wired into the agent. Clients
	// connect lazily (agent mode on or /mcp reload); mcpToolIndex maps the
	// model-facing tool names back to their server and remote tool name.
	mcpClients    map[string]mcpConnection
	mcpTools      []ollama.Tool
	mcpToolIndex  map[string]mcpToolRef
	mcpStatus     map[string]string
	mcpConnected  bool
	mcpConnecting bool
	// Read-only agent tools run as bubbletea commands so a slow web_search
	// never blocks the Update loop. pendingReadOnly holds the in-flight
	// calls in original order; stashedToolResults buffers results that
	// finished out of order until the head of the queue completes.
	pendingReadOnly    []ollama.ToolCall
	stashedToolResults map[string]toolResult

	// toolsForExecution is the pending list of calls being executed after
	// approval, plus their tool-result messages queued for the transcript.
	execCalls     []ollama.ToolCall
	execResults   []ChatMessage
	execDeniedIdx map[int]string // call index -> denial note text

	// streamer runs the chat stream; defaults to ollama.ChatStream but can be
	// swapped in tests to drive the agent loop without a live server.
	streamer func(ctx context.Context, model string, messages []ollama.Message, noThink bool, tools []ollama.Tool, ch chan<- ollama.StreamEvent, opts ...ollama.Option)

	// context controls: keepAlive is the raw Ollama keep_alive value ("" =
	// unset) and numCtx the context window (0 = unset); both persist.
	keepAlive string
	numCtx    int

	// sampling parameters, persisted like the context controls. Floats use
	// -1 as unset (0 is legal: greedy temperature); ints use 0 as unset.
	temp          float64
	topP          float64
	topK          int
	seed          int
	numPredict    int
	repeatPenalty float64

	// compaction: /compact and auto-compact replace a span of the transcript
	// with a single [compact context] summary. compacting is true while the
	// summarization stream runs; autoCompact gates the threshold trigger and
	// persists.
	compacting   bool
	compactStart int
	compactEnd   int
	autoCompact  bool

	searching       bool
	searchQuery     string
	searchCount     int
	searchSummarize bool
	summarizing     bool

	mascotFrame  int
	showHelp     bool
	errorMsg     string
	errorConn    bool
	showWelcome  bool
	systemPrompt string

	// centered overlay scroll state (help/sessions/approval modals): the
	// renderer records how far content can scroll, keys move the offset
	modalScroll    int
	modalScrollMax int

	// composerH is the current composer height (auto-grows 3→6 lines)
	composerH int

	// command palette (ctrl+p): fuzzy menu over slash commands and actions
	paletteOpen    bool
	paletteQuery   string
	paletteMatches []paletteItem
	paletteCursor  int

	// skills: discovered instruction packages (refreshed by /skill and when
	// agent mode turns on); activeSkills is the activation order, deduped.
	skills       []Skill
	activeSkills []string
	noThink      bool
	hist         *storage.History
	tabIndex     int
	tabMatches   []string
	cfg          *storage.Config

	streamCancel context.CancelFunc
	thinkingRaw  strings.Builder

	pending []ollama.Attachment

	// file picker fuzzy search: pressing / in the picker indexes the current
	// directory in the background, then typing filters files across the
	// whole subtree (fzf-style ordered-subsequence matching).
	fpSearch   bool
	fpQuery    string
	fpIndex    []fileHit
	fpWalking  bool
	fpMatches  []fileHit
	fpCursor   int
	fpTop      int
	fpWalkRoot string
	fpWalkErr  string

	// @-mention attach: typing @ in the composer fuzzy-searches the same
	// index the picker search builds, over the working directory captured
	// at startup. Token state mirrors the fp* picker fields above.
	mentionDir string
	atIndexed  bool
	atWalking  bool
	atWalkRoot string
	atWalkErr  string
	atIndex    []fileHit
	atQuery    string
	atMatches  []fileHit
	atCursor   int

	pendingRemoteNotice string

	// transcript search (ctrl+f): substring search over the rendered chat
	// with jump-to-match and in-place highlight
	transcriptSearch  bool
	transcriptQuery   string
	transcriptMatches []transcriptMatch
	transcriptCursor  int
	transcriptPrevY   int

	// chatContent mirrors the raw (un-highlighted) content handed to the
	// viewport so the search can index and restore it
	chatContent string

	imageRenders map[string]string

	history      []string
	historyPos   int
	historyDraft string

	sessionCursor int

	// sessionDeleteArmed is set by d in the sessions modal; y confirms the
	// delete, n/esc cancels
	sessionDeleteArmed bool

	// sessions modal fuzzy search: / inside the modal starts it, typing
	// filters over titles, models and message content, esc clears it
	sessionSearch bool
	sessionQuery  string

	// sessionTitle names the session on save — set by /save <title> or kept
	// from a restored session; empty titles derive from the first user msg
	sessionTitle string

	width       int
	height      int
	prevChromeH int

	// selectMode releases the mouse to the terminal so text can be selected
	// and copied natively. Toggled with ctrl+g or /select.
	selectMode bool

	// saveButtons holds the clickable save chips rendered under assistant
	// responses; recomputed on every chat content refresh.
	saveButtons []saveButtonHit

	// notice is a transient status-line message (e.g. where a response was
	// saved) that expires on its own.
	notice       string
	noticeIsErr  bool
	noticeExpiry time.Time

	// usage counters for /usage: cumulative prompt/eval tokens across the
	// current app session (not persisted). Reset with /usage reset.
	usagePrompt int64
	usageEval   int64

	// model management: /pull streams downloads into a dedicated screen
	// (statePulling) with per-layer progress; /delete asks for a one-key
	// confirmation; /show prints model details. pullChan carries events and
	// pullCancel aborts via the stream context.
	pullChan      chan ollama.PullEvent
	pullCancel    context.CancelFunc
	pullName      string
	pullStatus    string
	pullPercent   int // -1 = no progress data yet
	pullLayers    map[string]pullLayer
	deleteConfirm string // model name waiting for y/n

	// compaction confirmation: /compact shows a preview first and waits for
	// y/n/esc instead of destroying the transcript immediately.
	compactArmed     bool
	compactKeepTurns int

	// voice mode: hands-free listening, transcription and spoken replies
	// (ctrl+v or /voice).
	voiceMode      bool
	voicePhase     voicePhase
	voiceRec       *voice.Recorder
	voiceSpeak     *voice.Speaker
	voiceEvents    chan voice.Event
	voiceChunk     voice.Chunker
	voiceModelPath string
	voiceProgress  string // transient model download progress text

	// push-to-talk: terminals send no key-release events, so the hold is
	// tracked via the auto-repeat stream — repeats keep arriving while the
	// key is down, and their absence means it was released.
	voiceSpaceHeld bool
	voiceSawRepeat bool      // any auto-repeat seen for the current hold
	voiceLastSpace time.Time // most recent space press or repeat

	// preferredModel is the model requested on the command line (--model).
	// It wins over cfg.LastModel when the model list first loads.
	preferredModel string
	// pickerNotice replaces the model picker's subtitle with an error, e.g.
	// when --model names a model the server doesn't have.
	pickerNotice string
}

// PreferModel asks the app to open name once the model list loads, instead
// of the last-used model. An unknown name falls back to the model picker
// with an error notice.
func (a *App) PreferModel(name string) {
	a.preferredModel = strings.TrimSpace(name)
}

// findModel returns the index of the model whose name matches name, with or
// without the ":latest" tag and ignoring case, or -1.
func (a *App) findModel(name string) int {
	want := strings.ToLower(ollama.FormatModelName(strings.TrimSpace(name)))
	for i, m := range a.models {
		if strings.ToLower(ollama.FormatModelName(m.Name)) == want {
			return i
		}
	}
	return -1
}

func NewApp() *App {
	ta := textarea.New()
	ta.Placeholder = "Ask anything... (or / for commands)"
	ta.Prompt = "▸ "
	ta.ShowLineNumbers = false
	ta.CharLimit = 0
	// one row at rest: the textarea draws its prompt on every row, so a
	// taller empty editor renders as a stack of bare "▸" lines. growComposer
	// expands it only while the draft actually spans more lines.
	ta.SetHeight(1)
	// enter submits (handled by the app), shift+enter inserts a newline
	ta.KeyMap.InsertNewline.SetKeys("shift+enter")
	ta.Focus()

	vp := viewport.New(80, 20)
	vp.Style = lipgloss.NewStyle().Padding(0, 2)

	sp := spinner.New(spinner.WithSpinner(spinner.MiniDot))

	fp := filepicker.New()
	fp.AllowedTypes = pickerAllowedTypes()
	fp.ShowPermissions = false
	fp.ShowSize = true
	fp.AutoHeight = false
	km := filepicker.DefaultKeyMap()
	// esc stays reserved for leaving the picker; navigation uses h/l or arrows.
	km.Back = key.NewBinding(key.WithKeys("h", "backspace", "left"))
	fp.KeyMap = km
	if home, err := os.UserHomeDir(); err == nil {
		fp.CurrentDirectory = home
	}

	a := &App{
		state:       stateLoading,
		showWelcome: true,
		input:       ta,
		chatView:    vp,
		spinner:     sp,
		filePicker:  fp,
		streamer:    ollama.ChatStream,
		composerH:   1,
	}

	// the @-mention walk root: the process working directory, fixed at
	// startup (the TUI never changes cwd); fall back to home if it is
	// unreadable
	if wd, err := os.Getwd(); err == nil {
		a.mentionDir = wd
	} else if home, err := os.UserHomeDir(); err == nil {
		a.mentionDir = home
	}

	var err error
	a.hist, err = storage.LoadHistory()
	if err != nil {
		a.hist = &storage.History{Sessions: []storage.Session{}}
	}

	a.cfg, err = storage.LoadConfig()
	if err != nil {
		a.cfg = &storage.Config{}
	}
	if a.cfg.BaseURL != "" &&
		env.Get("BASE_URL") == "" &&
		strings.TrimSpace(os.Getenv("OLLAMA_HOST")) == "" {
		// a server saved via /remote wins over the default, but explicit
		// environment variables still take precedence
		ollama.BaseURL = a.cfg.BaseURL
	}
	// a key saved via /apikey (config.json) applies the same way: explicit
	// OLLAMA_API_KEY wins over the persisted value
	if a.cfg.APIKey != "" && strings.TrimSpace(os.Getenv("OLLAMA_API_KEY")) == "" {
		ollama.APIKey = a.cfg.APIKey
	}
	if a.cfg.Theme != "" {
		SetThemeByName(a.cfg.Theme)
	}
	a.sessionAllowed = map[string]bool{}
	if a.cfg.SearchCount > 0 {
		a.searchCount = a.cfg.SearchCount
	}
	if a.cfg.SystemPrompt != "" {
		a.systemPrompt = a.cfg.SystemPrompt
	}
	if a.cfg.NoThink {
		a.noThink = true
	}
	if a.cfg.AgentMode {
		a.agentMode = true
	}
	if a.cfg.PlanMode {
		a.planMode = true
	}
	if a.cfg.ApprovalPolicy == "always" || a.cfg.ApprovalPolicy == "never" || a.cfg.ApprovalPolicy == "ask" {
		a.approvalPolicy = a.cfg.ApprovalPolicy
	}
	if a.cfg.AgentRounds > 0 {
		a.agentRoundCap = a.cfg.AgentRounds
	}
	if n := a.cfg.AgentCommandTimeout; n > 0 {
		a.agentCommandTimeout = n
	}
	if s := a.cfg.KeepAlive; s != "" {
		a.keepAlive = s
	}
	if n := a.cfg.NumCtx; n > 0 {
		a.numCtx = n
	}
	if v := a.cfg.Temperature; v != 0 {
		a.temp = v
	}
	if v := a.cfg.TopP; v != 0 {
		a.topP = v
	}
	a.topK = a.cfg.TopK
	a.seed = a.cfg.Seed
	a.numPredict = a.cfg.NumPredict
	if v := a.cfg.RepeatPenalty; v != 0 {
		a.repeatPenalty = v
	}
	a.sessionAllowed = map[string]bool{}

	a.refreshSkills()
	a.initVoice()

	// auto-compact defaults on; an explicit persisted false opts out
	a.autoCompact = true
	if a.cfg.AutoCompact != nil {
		a.autoCompact = *a.cfg.AutoCompact
	}

	return a
}

func (a *App) Init() tea.Cmd {
	return tea.Batch(
		a.loadModels,
		a.tickMascot(),
		a.waitForVoiceEvent(),
		a.mcpMaybeConnect(),
	)
}

func (a *App) loadModels() tea.Msg {
	models, err := ollama.ListModels()
	return modelListMsg{models: models, err: err}
}

func (a *App) tickMascot() tea.Cmd {
	return tea.Tick(time.Millisecond*80, func(t time.Time) tea.Msg {
		return t
	})
}

func (a *App) setNotice(text string, isErr bool) {
	a.notice = text
	a.noticeIsErr = isErr
	a.noticeExpiry = time.Now().Add(4 * time.Second)
}

// tildePath shortens a path for display by replacing the home directory
// prefix with ~.
func tildePath(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	if p == home {
		return "~"
	}
	if strings.HasPrefix(p, home+string(filepath.Separator)) {
		return "~" + p[len(home):]
	}
	return p
}

func (a *App) addSystemMessage(content string) {
	a.messages = append(a.messages, ChatMessage{
		Role:    "system",
		Content: content,
		Time:    time.Now(),
	})
	a.refreshChatView()
}

func (a *App) filterModels() {
	if a.searchInput == "" {
		a.filteredIdx = make([]int, len(a.models))
		for i := range a.models {
			a.filteredIdx[i] = i
		}
	} else {
		lower := strings.ToLower(a.searchInput)
		a.filteredIdx = nil
		for i, m := range a.models {
			if strings.Contains(strings.ToLower(m.Name), lower) {
				a.filteredIdx = append(a.filteredIdx, i)
			}
		}
	}
	if a.cursor >= len(a.filteredIdx) {
		a.cursor = len(a.filteredIdx) - 1
	}
	if a.cursor < 0 && len(a.filteredIdx) > 0 {
		a.cursor = 0
	}
}

func (a *App) cycleTheme() {
	CycleTheme()
	a.persistConfig()
}

func (a *App) persistConfig() {
	if a.cfg == nil {
		a.cfg = &storage.Config{}
	}
	a.cfg.Theme = CurrentTheme.Name
	a.cfg.LastModel = a.chatModel
	a.cfg.SearchCount = a.searchCount
	a.cfg.SystemPrompt = a.systemPrompt
	a.cfg.NoThink = a.noThink
	a.cfg.VoiceModel = a.voiceModelPath
	ac := a.autoCompact
	a.cfg.AutoCompact = &ac
	a.cfg.PlanMode = a.planMode
	a.cfg.ApprovalPolicy = a.approvalPolicy
	a.cfg.AgentRounds = a.agentRoundCap
	a.cfg.AgentCommandTimeout = a.agentCommandTimeout
	a.cfg.AgentMode = a.agentMode
	a.cfg.KeepAlive = a.keepAlive
	a.cfg.NumCtx = a.numCtx
	a.cfg.Temperature = a.temp
	a.cfg.TopP = a.topP
	a.cfg.TopK = a.topK
	a.cfg.Seed = a.seed
	a.cfg.NumPredict = a.numPredict
	a.cfg.RepeatPenalty = a.repeatPenalty
	_ = storage.SaveConfig(a.cfg)
}

// streamOptions translates the persisted context settings into request
// options for every outgoing chat request.

func (a *App) refreshChatView() {
	atBottom := a.chatView.AtBottom()
	a.setChatContent(a.renderChatMessages())
	if a.transcriptSearch {
		// keep the match list and the highlight in sync with fresh content
		a.refreshTranscriptMatches()
		a.applyTranscriptSelection()
		return
	}
	if atBottom {
		a.chatView.GotoBottom()
	}
}

// setChatContent hands content to the viewport and remembers the raw
// string so the transcript search can index it and restore the
// un-highlighted version when it closes.
func (a *App) setChatContent(content string) {
	a.chatContent = content
	a.chatView.SetContent(content)
}

// renderToolApproval renders the live chat behind a centered approval modal
// (the diff, the tool name and the verdict hints stay readable even when the
// diff is long — ↑↓/pgup/pgdn scroll it).
func (a *App) renderToolApproval(t Theme) string {
	a.renderChat(t)
	title := "Approve tool call"
	if a.approvalCurrent != nil {
		title = "Approve " + a.approvalCurrent.Function.Name
	}
	return a.renderModal(t, title, a.renderApprovalCard(t))
}

func (a *App) View() string {
	if !a.ready {
		return "Loading PrettyLama..."
	}

	t := CurrentTheme

	switch a.state {
	case stateLoading:
		return a.renderLoading(t)
	case stateModelPicker:
		return a.renderModelPicker(t)
	case stateChatting, stateSaving:
		return a.renderChat(t)
	case stateSessions:
		return a.renderSessions(t)
	case stateFilePicker:
		return a.renderFilePicker(t)
	case stateToolApproval:
		return a.renderToolApproval(t)
	case statePulling:
		return a.renderPull(t)
	case stateError:
		return a.renderError(t)
	default:
		return a.renderModelPicker(t)
	}
}
