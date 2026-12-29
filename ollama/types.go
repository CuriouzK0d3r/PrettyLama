package ollama

import "time"

type ListResponse struct {
	Models []Model `json:"models"`
}

type Model struct {
	Name       string    `json:"name"`
	ModifiedAt time.Time `json:"modified_at"`
	Size       int64     `json:"size"`
	Digest     string    `json:"digest"`
}

type ChatRequest struct {
	Model     string         `json:"model"`
	Messages  []Message      `json:"messages"`
	Stream    bool           `json:"stream"`
	Think     any            `json:"think,omitempty"`
	Tools     []Tool         `json:"tools,omitempty"`
	KeepAlive any            `json:"keep_alive,omitempty"`
	Options   map[string]any `json:"options,omitempty"`
}

// Tool describes a function the model may call. Parameters is a JSON-schema
// object (kept as any so callers can build it with maps/structs).
type Tool struct {
	Type     string       `json:"type"` // always "function"
	Function ToolFunction `json:"function"`
}

type ToolFunction struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Parameters  any    `json:"parameters"`
}

// ToolCall is a function invocation requested by the model. Arguments arrive
// from Ollama as a JSON object once the stream is reassembled.
type ToolCall struct {
	Index    *int             `json:"index,omitempty"`
	ID       string           `json:"id,omitempty"`
	Type     string           `json:"type,omitempty"`
	Function ToolCallFunction `json:"function"`
}

type ToolCallFunction struct {
	Name      string `json:"name"`
	Arguments any    `json:"arguments"`
}

// Attachment describes a file attached to a chat message. Text attachments
// carry their (possibly truncated) content inline so saved sessions stay
// self-contained; images keep only metadata and are re-read at send time.
type Attachment struct {
	Path      string `json:"path,omitempty"`
	Name      string `json:"name,omitempty"`
	Size      int64  `json:"size,omitempty"`
	Kind      string `json:"kind,omitempty"` // "text" or "image"
	Text      string `json:"text,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Width     int    `json:"width,omitempty"`
	Height    int    `json:"height,omitempty"`
}

type Message struct {
	Role        string       `json:"role"`
	Content     string       `json:"content"`
	Thinking    string       `json:"thinking,omitempty"`
	Attachments []Attachment `json:"attachments,omitempty"`
	Images      []string     `json:"images,omitempty"`

	// Tool-related fields. ToolCalls appears on assistant messages that ask
	// the model to run a function; ToolCallID + Name identify a tool result
	// message so the server can pair it with its originating call.
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Name       string     `json:"name,omitempty"`
}

type ChatResponse struct {
	Model     string  `json:"model"`
	CreatedAt string  `json:"created_at"`
	Message   Message `json:"message"`
	Done      bool    `json:"done"`

	EvalCount          int64 `json:"eval_count,omitempty"`
	EvalDuration       int64 `json:"eval_duration,omitempty"`
	PromptEvalCount    int64 `json:"prompt_eval_count,omitempty"`
	PromptEvalDuration int64 `json:"prompt_eval_duration,omitempty"`
	TotalDuration      int64 `json:"total_duration,omitempty"`
}

// RunningModel describes one model currently loaded in the Ollama server's
// memory (GET /api/ps): resident size, VRAM share and keep-alive expiry.
type RunningModel struct {
	Name      string    `json:"name"`
	Model     string    `json:"model"`
	Digest    string    `json:"digest"`
	Size      int64     `json:"size"`      // bytes resident in memory
	SizeVRAM  int64     `json:"size_vram"` // bytes held on the GPU
	ExpiresAt time.Time `json:"expires_at"`
}

// RunningResponse is the JSON envelope of GET /api/ps.
type RunningResponse struct {
	Models []RunningModel `json:"models"`
}

type ModelInfo struct {
	Name         string
	SizeHuman    string
	ModifiedAgo  string
	IsCloudModel bool
}

// ModelDetails carries the server's /api/show summary for one model.
type ModelDetails struct {
	Family        string         `json:"family,omitempty"`
	ParameterSize string         `json:"parameter_size,omitempty"`
	Quantization  string         `json:"quantization_level,omitempty"`
	Format        string         `json:"format,omitempty"`
	ModifiedAt    time.Time      `json:"modified_at,omitempty"`
	Size          int64          `json:"size,omitempty"`
	Capabilities  []string       `json:"capabilities,omitempty"`
	ModelParams   map[string]any `json:"-"` // top-level model_info (params like "general.parameter_count")
}

// ShowResponse is the JSON envelope of GET /api/show.
type ShowResponse struct {
	Details   ModelDetails   `json:"details"`
	ModelInfo map[string]any `json:"model_info,omitempty"`
}

type WebSearchRequest struct {
	Query      string `json:"query"`
	MaxResults int    `json:"max_results,omitempty"`
}

type WebSearchResult struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Content string `json:"content"`
}

type WebSearchResponse struct {
	Results []WebSearchResult `json:"results"`
}
