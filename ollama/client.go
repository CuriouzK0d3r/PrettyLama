package ollama

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/CuriouzK0d3r/PrettyLama/internal/env"
)

// BaseURL is the Ollama server endpoint. It can be overridden with the
// PRETTYLAMA_BASE_URL or OLLAMA_HOST environment variables (OLLAMA_HOST
// follows Ollama's own convention and may be a bare host:port).
var BaseURL = "http://localhost:11434"

// APIKey is the persisted fallback for the web-search key: the app sets it
// from config.json at startup (via /apikey), and it only applies when the
// OLLAMA_API_KEY environment variable is absent (the env var always wins,
// mirroring BaseURL's precedence).
var APIKey string

func init() {
	if u := env.Get("BASE_URL"); u != "" {
		BaseURL = ResolveBaseURL(u)
	} else if h := strings.TrimSpace(os.Getenv("OLLAMA_HOST")); h != "" {
		BaseURL = ResolveBaseURL(h)
	}
}

// ResolveBaseURL normalizes a user-supplied host/URL into a full base URL.
// Bare host:port values get the http:// scheme; any trailing slash is removed.
func ResolveBaseURL(host string) string {
	host = strings.TrimSpace(host)
	if host == "" {
		return "http://localhost:11434"
	}
	if !strings.HasPrefix(host, "http://") && !strings.HasPrefix(host, "https://") {
		host = "http://" + host
	}
	return strings.TrimRight(host, "/")
}

// ParseBaseURL validates an address given to /remote and returns a full base
// URL. Bare hosts and http:// URLs without an explicit port default to
// Ollama's port 11434; https:// URLs are left untouched. Unlike
// ResolveBaseURL it reports invalid input instead of guessing.
func ParseBaseURL(input string) (string, error) {
	s := strings.TrimSpace(input)
	if s == "" {
		return "", errors.New("no address given")
	}
	if strings.ContainsAny(s, " \t\r\n") {
		return "", fmt.Errorf("invalid address %q", input)
	}
	if !strings.Contains(s, "://") {
		if !strings.Contains(s, ":") {
			s += ":11434"
		}
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", fmt.Errorf("invalid address %q", input)
	}
	if u.Port() == "" && u.Scheme == "http" {
		u.Host = net.JoinHostPort(u.Hostname(), "11434")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// httpClient has no timeout: it is used exclusively for streaming responses
// which must stay open for the duration of generation.
var httpClient = &http.Client{Timeout: 0}

// listClient is used for short, non-streaming requests so an unreachable
// server fails fast instead of hanging forever.
var listClient = &http.Client{Timeout: 10 * time.Second}

var WebSearchURL = "https://ollama.com/api/web_search"

var webSearchClient = &http.Client{Timeout: 30 * time.Second}

// fetchClient bounds web page fetches triggered by the agent's fetch_url
// tool so a slow site cannot stall a run.
var fetchClient = &http.Client{Timeout: 15 * time.Second}

// FetchURL GETs a URL and returns up to maxBytes of the body plus the
// response content type. Non-2xx statuses become errors.
func FetchURL(url string, maxBytes int) ([]byte, string, error) {
	resp, err := fetchClient.Get(url)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, resp.Header.Get("Content-Type"), fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body := make([]byte, maxBytes)
	n, err := io.ReadFull(io.LimitReader(resp.Body, int64(maxBytes)), body)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, resp.Header.Get("Content-Type"), err
	}
	return body[:n], resp.Header.Get("Content-Type"), nil
}

// ErrStreamCanceled is reported when a streaming request is canceled by the
// caller (e.g. the user pressed escape to stop generation).
var ErrStreamCanceled = errors.New("stream canceled")

// ErrStreamIncomplete is reported when the HTTP stream ends before Ollama
// sent its final done chunk — typically a dropped connection mid-reply.
// The UI uses it to resume the reply automatically.
var ErrStreamIncomplete = errors.New("the connection dropped before the reply finished")

func WebSearch(query string, maxResults int) ([]WebSearchResult, error) {
	// environment first, then the key persisted by /apikey (config.json)
	apiKey := strings.TrimSpace(os.Getenv("OLLAMA_API_KEY"))
	if apiKey == "" {
		apiKey = APIKey
	}
	if apiKey == "" {
		return nil, fmt.Errorf("no Ollama API key — set OLLAMA_API_KEY or run /apikey <key> (free key at https://ollama.com/settings/keys)")
	}

	reqBody := WebSearchRequest{Query: query}
	if maxResults > 0 {
		reqBody.MaxResults = maxResults
	}

	jsonBody, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to encode search request: %w", err)
	}

	req, err := http.NewRequest("POST", WebSearchURL, bytes.NewReader(jsonBody))
	if err != nil {
		return nil, fmt.Errorf("failed to build search request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)

	resp, err := webSearchClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("search request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		switch resp.StatusCode {
		case http.StatusUnauthorized:
			return nil, fmt.Errorf("web search unauthorized — check your API key (OLLAMA_API_KEY or /apikey) at ollama.com/settings/keys")
		case http.StatusTooManyRequests:
			return nil, fmt.Errorf("web search rate limit reached — try again soon or upgrade your Ollama plan")
		default:
			return nil, fmt.Errorf("web search error (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
		}
	}

	var out WebSearchResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("failed to decode search results: %w", err)
	}

	return out.Results, nil
}

// HasAPIKey reports whether a web-search key is available: the
// OLLAMA_API_KEY environment variable first, then the persisted /apikey
// value (APIKey).
func HasAPIKey() bool {
	if strings.TrimSpace(os.Getenv("OLLAMA_API_KEY")) != "" {
		return true
	}
	return APIKey != ""
}

// PullEvent is one line of the /api/pull stream: a status line (possibly
// with progress bytes for layer downloads) or, at the end, the success/
// failure verdict. Digest links a progress line to its layer.
type PullEvent struct {
	Status    string `json:"status"`
	Digest    string `json:"digest,omitempty"`
	Total     int64  `json:"total,omitempty"`
	Completed int64  `json:"completed,omitempty"`
	Error     string `json:"error,omitempty"`
}

// Percent returns 0..100 for a progress event, -1 when no progress data is
// present (status-only lines like "pulling manifest").
func (e PullEvent) Percent() int {
	if e.Total <= 0 {
		return -1
	}
	p := int(float64(e.Completed) / float64(e.Total) * 100)
	if p > 100 {
		p = 100
	}
	return p
}

// PullModel streams a model download from the server. Progress lines (and
// the final success/error) arrive on ch, which is closed when done. The
// context cancels the download, matching ChatStream's contract.
func PullModel(ctx context.Context, name string, ch chan<- PullEvent) {
	defer close(ch)

	reqBody := struct {
		Name   string `json:"name"`
		Stream bool   `json:"stream"`
	}{Name: name, Stream: true}
	jsonBody, err := json.Marshal(reqBody)
	if err != nil {
		ch <- PullEvent{Error: err.Error()}
		return
	}

	req, err := http.NewRequestWithContext(ctx, "POST", BaseURL+"/api/pull", bytes.NewReader(jsonBody))
	if err != nil {
		ch <- PullEvent{Error: err.Error()}
		return
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := httpClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		ch <- PullEvent{Error: fmt.Sprintf("failed to connect: %v", err)}
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		ch <- PullEvent{Error: fmt.Sprintf("ollama API error: %s", string(body))}
		return
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 1024*1024), 1024*1024)
	for scanner.Scan() {
		if ctx.Err() != nil {
			return
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var ev PullEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue
		}
		if ev.Error != "" {
			ch <- ev
			return
		}
		if ev.Status == "success" {
			ch <- ev
			return
		}
		ch <- ev
	}
	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		ch <- PullEvent{Error: err.Error()}
	}
}

// DeleteModel removes a locally pulled model. Cloud models are refused by
// the server itself; the caller surfaces that message as-is.
func DeleteModel(name string) error {
	reqBody := struct {
		Name string `json:"name"`
	}{Name: name}
	jsonBody, err := json.Marshal(reqBody)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodDelete, BaseURL+"/api/delete", bytes.NewReader(jsonBody))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := listClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to connect to ollama: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("ollama API error: %s", string(body))
	}
	return nil
}

// ShowModel fetches a model's details and metadata via GET /api/show.
func ShowModel(name string) (ModelDetails, error) {
	resp, err := listClient.Get(BaseURL + "/api/show?name=" + url.QueryEscape(name))
	if err != nil {
		return ModelDetails{}, fmt.Errorf("failed to connect to ollama: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return ModelDetails{}, fmt.Errorf("ollama API error: %s", string(body))
	}

	var out ShowResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return ModelDetails{}, fmt.Errorf("failed to decode response: %w", err)
	}
	// model_info (architecture, parameter_count, …) is a top-level object
	// of /api/show, separate from details
	out.Details.ModelParams = out.ModelInfo
	return out.Details, nil
}

// VersionResponse is the JSON envelope of GET /api/version.
type VersionResponse struct {
	Version string `json:"version"`
}

// ServerVersion fetches the Ollama server's own version (GET /api/version),
// so /version can show the client and server side by side.
func ServerVersion() (string, error) {
	resp, err := listClient.Get(BaseURL + "/api/version")
	if err != nil {
		return "", fmt.Errorf("failed to connect to ollama: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("ollama API error: %s", string(body))
	}

	var out VersionResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", fmt.Errorf("failed to decode response: %w", err)
	}
	return out.Version, nil
}

func ListModels() ([]Model, error) {
	resp, err := listClient.Get(BaseURL + "/api/tags")
	if err != nil {
		return nil, fmt.Errorf("failed to connect to ollama: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("ollama API error: %s", string(body))
	}

	var list ListResponse
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	return list.Models, nil
}

// ListRunning returns the models currently loaded in the server's memory
// (GET /api/ps) — resident size, VRAM use and keep-alive expiry per model.
func ListRunning() ([]RunningModel, error) {
	resp, err := listClient.Get(BaseURL + "/api/ps")
	if err != nil {
		return nil, fmt.Errorf("failed to connect to ollama: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("ollama API error: %s", string(body))
	}

	var running RunningResponse
	if err := json.NewDecoder(resp.Body).Decode(&running); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}
	return running.Models, nil
}

func ChatStream(ctx context.Context, model string, messages []Message, noThink bool, tools []Tool, ch chan<- StreamEvent, opts ...Option) {
	defer close(ch)

	reqBody := ChatRequest{
		Model:    model,
		Messages: messages,
		Stream:   true,
	}
	if noThink {
		reqBody.Think = false
	}
	if len(tools) > 0 {
		reqBody.Tools = tools
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&reqBody)
		}
	}

	jsonBody, err := json.Marshal(reqBody)
	if err != nil {
		ch <- StreamEvent{Error: err}
		return
	}

	req, err := http.NewRequestWithContext(ctx, "POST", BaseURL+"/api/chat", bytes.NewReader(jsonBody))
	if err != nil {
		ch <- StreamEvent{Error: err}
		return
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := httpClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		ch <- StreamEvent{Error: fmt.Errorf("failed to connect: %w", err)}
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		ch <- StreamEvent{Error: fmt.Errorf("API error: %s", string(body))}
		return
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 1024*1024), 1024*1024)

	// Tool calls stream incrementally: Ollama sends name/arguments fragments
	// across several chunks, possibly with parallel calls indexed by position.
	// Accumulate them by index and reassemble the arguments into a single JSON
	// object before reporting.
	var toolAcc []ToolCall
	// sawDone flips when the final done chunk arrives; a stream that ends
	// without it (and without an error) was cut off mid-reply.
	sawDone := false

	for scanner.Scan() {
		if ctx.Err() != nil {
			return
		}

		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		var cr ChatResponse
		if err := json.Unmarshal([]byte(line), &cr); err != nil {
			continue
		}

		for i, tc := range cr.Message.ToolCalls {
			idx := i
			if tc.Index != nil {
				idx = *tc.Index
			}
			for len(toolAcc) <= idx {
				toolAcc = append(toolAcc, ToolCall{})
			}
			cur := toolAcc[idx]
			if tc.ID != "" {
				cur.ID = tc.ID
			}
			if tc.Type != "" {
				cur.Type = tc.Type
			}
			if tc.Index != nil {
				cur.Index = tc.Index
			}
			if tc.Function.Name != "" {
				cur.Function.Name = tc.Function.Name
			}
			cur.Function.Arguments = accumulateToolArgs(cur.Function.Arguments, tc.Function.Arguments)
			toolAcc[idx] = cur
		}

		ch <- StreamEvent{Content: cr.Message.Content, Thinking: cr.Message.Thinking}

		if cr.Done {
			sawDone = true
			ch <- StreamEvent{
				Done: true,
				Stats: &Stats{
					EvalCount:          cr.EvalCount,
					EvalDuration:       cr.EvalDuration,
					PromptEvalCount:    cr.PromptEvalCount,
					PromptEvalDuration: cr.PromptEvalDuration,
					TotalDuration:      cr.TotalDuration,
				},
			}
			break
		}
	}

	if len(toolAcc) > 0 {
		final := make([]ToolCall, len(toolAcc))
		for i, tc := range toolAcc {
			tc.Function.Arguments = reassembleToolArgs(tc.Function.Arguments)
			final[i] = tc
		}
		ch <- StreamEvent{ToolCalls: final}
	}

	if err := scanner.Err(); err != nil {
		if ctx.Err() != nil {
			return
		}
		ch <- StreamEvent{Error: err}
		return
	}
	// The scanner hit EOF without an error but also without the final done
	// chunk: the body was cut off mid-reply (proxy timeout, network drop,
	// server crash). Caller-side cancellation stays silent.
	if !sawDone && ctx.Err() == nil {
		ch <- StreamEvent{Error: ErrStreamIncomplete}
	}
}

// Option mutates a ChatRequest before it is sent, letting callers layer
// context settings (keep_alive, num_ctx) on top of the standard fields.
type Option func(*ChatRequest)

// WithKeepAlive sets how long the model stays loaded after the request
// (Ollama semantics: "5m", 0 = unload immediately, -1 = keep forever).
func WithKeepAlive(v any) Option {
	return func(r *ChatRequest) { r.KeepAlive = v }
}

// WithNumCtx sets the context-window size (options.num_ctx).
func WithNumCtx(n int) Option {
	return func(r *ChatRequest) {
		if r.Options == nil {
			r.Options = map[string]any{}
		}
		r.Options["num_ctx"] = n
	}
}

// WithOption sets an arbitrary sampling/runner option (options.<key>).
func WithOption(key string, v any) Option {
	return func(r *ChatRequest) {
		if r.Options == nil {
			r.Options = map[string]any{}
		}
		r.Options[key] = v
	}
}

// WithTemperature sets the sampling temperature (0 disables sampling).
func WithTemperature(v float64) Option { return WithOption("temperature", v) }

// WithTopP sets nucleus sampling's cumulative probability cutoff.
func WithTopP(v float64) Option { return WithOption("top_p", v) }

// WithTopK keeps only the k most likely next tokens.
func WithTopK(v int) Option { return WithOption("top_k", v) }

// WithSeed forces a deterministic sample when non-zero.
func WithSeed(v int) Option { return WithOption("seed", v) }

// WithNumPredict caps the number of tokens generated for this request.
func WithNumPredict(v int) Option { return WithOption("num_predict", v) }

// WithRepeatPenalty penalizes reusing the same tokens (1.0 = no penalty).
func WithRepeatPenalty(v float64) Option { return WithOption("repeat_penalty", v) }

// OptionFromConfig translates persisted context settings into request
// options. Nil returns mean "send nothing".
func OptionFromConfig(keepAlive string, numCtx int) []Option {
	var opts []Option
	if s := strings.TrimSpace(keepAlive); s != "" {
		if d, err := strconv.Atoi(s); err == nil {
			opts = append(opts, WithKeepAlive(d))
		} else {
			opts = append(opts, WithKeepAlive(s))
		}
	}
	if numCtx > 0 {
		opts = append(opts, WithNumCtx(numCtx))
	}
	return opts
}

type StreamEvent struct {
	Content   string
	Thinking  string
	ToolCalls []ToolCall
	Error     error
	Done      bool
	Stats     *Stats
}

// Stats carries the usage counters from the final stream chunk so the UI can
// show generation speed for the last reply.
type Stats struct {
	EvalCount          int64
	EvalDuration       int64
	PromptEvalCount    int64
	PromptEvalDuration int64
	TotalDuration      int64
}

// TokPerSec converts the eval counters into tokens per second; 0 when the
// server reported no evaluation time or count.
func (s Stats) TokPerSec() float64 {
	if s.EvalDuration <= 0 {
		return 0
	}
	return float64(s.EvalCount) / (float64(s.EvalDuration) / float64(time.Second))
}

// TokenCount is the number of tokens the reply took to generate.
func (s Stats) TokenCount() int64 {
	return s.EvalCount
}

// accumulateToolArgs concatenates streamed argument fragments into a single
// JSON string. Ollama sends arguments as a string that grows across chunks, so
// joining them produces the full JSON object once the stream ends.
func accumulateToolArgs(existing, incoming any) string {
	return toolArgString(existing) + toolArgString(incoming)
}

// reassembleToolArgs turns the concatenated argument string into a map the
// caller can read fields from. If the value isn't valid JSON it is returned as
// a raw string so nothing is lost.
func reassembleToolArgs(v any) any {
	s := strings.TrimSpace(toolArgString(v))
	if s == "" {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(s), &out); err == nil {
		return out
	}
	return s
}

func toolArgString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case []byte:
		return string(t)
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprintf("%v", v)
		}
		return string(b)
	}
}

func FormatModelName(name string) string {
	name = strings.TrimSuffix(name, ":latest")
	return name
}

func FormatSize(size int64) string {
	if size <= 0 {
		return "cloud"
	}
	const unit = 1024
	if size < unit {
		return fmt.Sprintf("%d B", size)
	}
	div, exp := int64(unit), 0
	for n := size / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(size)/float64(div), "KMGT"[exp])
}

func FormatTimeAgo(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%dw ago", int(d.Hours()/(24*7)))
	default:
		return fmt.Sprintf("%dmo ago", int(d.Hours()/(24*30)))
	}
}

var llamaFacts = []string{
	"Llamas can carry 25-30% of their body weight for 5-8 miles!",
	"A baby llama is called a 'cria' — how cute is that?",
	"Llamas hum when they're happy, curious, or content!",
	"Llamas are related to camels but have no humps!",
	"Llamas can spit green, partially digested food up to 10 feet!",
	"Inca emperors used llamas as sacred animals in rituals!",
	"Llamas have three stomach compartments for digesting tough plants!",
	"Llamas can recognize their own reflections in mirrors!",
	"The average llama lives 15-25 years!",
	"Llamas were domesticated over 5,000 years ago in Peru!",
	"Llamas have banana-shaped ears that they use to communicate mood!",
	"A group of llamas is called an 'unlikely' — no, really!",
	"Llamas can run up to 35 miles per hour!",
	"Llamas' soft feet have two toes with leathery pads!",
	"Llamas are highly intelligent and can learn simple tasks!",
}

func RandomLlamaFact() string {
	return llamaFacts[time.Now().UnixNano()%int64(len(llamaFacts))]
}
