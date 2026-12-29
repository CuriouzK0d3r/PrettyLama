// Package oneshot answers a single prompt without the TUI: it streams one
// model reply to a writer and returns. It powers `prettylama -p "..."` and
// piped input such as `git diff | prettylama -p "review this"`.
package oneshot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"
	"github.com/CuriouzK0d3r/PrettyLama/storage"
)

// Request describes one non-interactive question.
type Request struct {
	Model  string // model name; required
	Prompt string // the instruction (the -p flag); may be empty if Input is set
	Input  string // extra context, typically read from piped stdin
	System string // optional system prompt
	// NoThink asks thinking models to skip their reasoning phase.
	NoThink bool
	// Options are extra Ollama request options (sampling, num_ctx, ...).
	Options []ollama.Option
}

// ErrNoModel is returned when no model was given and none can be inferred.
var ErrNoModel = errors.New("no model selected: pass --model <name> (or pick one in the TUI once so it is remembered)")

// ErrEmpty is returned when there is neither a prompt nor piped input.
var ErrEmpty = errors.New("nothing to send: pass -p \"<prompt>\" and/or pipe input on stdin")

// UserMessage combines the prompt and piped input into one user turn. The
// input is fenced so the model can tell the instruction from the material.
func UserMessage(prompt, input string) string {
	prompt = strings.TrimSpace(prompt)
	input = strings.TrimRight(input, "\n")
	switch {
	case input == "":
		return prompt
	case prompt == "":
		return input
	default:
		return prompt + "\n\n```\n" + input + "\n```"
	}
}

// Run sends req and streams the reply's content to out. Reasoning from
// thinking models is not printed. It returns when the reply is complete,
// ctx is cancelled, or the server reports an error.
func Run(ctx context.Context, req Request, out io.Writer) error {
	if strings.TrimSpace(req.Model) == "" {
		return ErrNoModel
	}
	content := UserMessage(req.Prompt, req.Input)
	if strings.TrimSpace(content) == "" {
		return ErrEmpty
	}

	var msgs []ollama.Message
	if s := strings.TrimSpace(req.System); s != "" {
		msgs = append(msgs, ollama.Message{Role: "system", Content: s})
	}
	msgs = append(msgs, ollama.Message{Role: "user", Content: content})

	ch := make(chan ollama.StreamEvent, 16)
	go ollama.ChatStream(ctx, req.Model, msgs, req.NoThink, nil, ch, req.Options...)

	wroteAny, endsWithNewline := false, false
	for ev := range ch {
		if ev.Error != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return cleanAPIError(ev.Error)
		}
		if ev.Content != "" {
			if _, err := io.WriteString(out, ev.Content); err != nil {
				return err
			}
			wroteAny = true
			endsWithNewline = strings.HasSuffix(ev.Content, "\n")
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if wroteAny && !endsWithNewline {
		fmt.Fprintln(out)
	}
	return nil
}

// OptionsFromConfig turns the persisted request settings (keep_alive,
// num_ctx and sampling parameters) into Ollama options, so one-shot answers
// use the same settings as the TUI. Zero values, and the -1 "unset"
// sentinel for floats, send nothing.
func OptionsFromConfig(cfg *storage.Config) []ollama.Option {
	if cfg == nil {
		return nil
	}
	opts := ollama.OptionFromConfig(cfg.KeepAlive, cfg.NumCtx)
	if v := cfg.Temperature; v > 0 {
		opts = append(opts, ollama.WithTemperature(v))
	}
	if v := cfg.TopP; v > 0 {
		opts = append(opts, ollama.WithTopP(v))
	}
	if v := cfg.TopK; v > 0 {
		opts = append(opts, ollama.WithTopK(v))
	}
	if v := cfg.Seed; v != 0 {
		opts = append(opts, ollama.WithSeed(v))
	}
	if v := cfg.NumPredict; v > 0 {
		opts = append(opts, ollama.WithNumPredict(v))
	}
	if v := cfg.RepeatPenalty; v > 0 {
		opts = append(opts, ollama.WithRepeatPenalty(v))
	}
	return opts
}

// cleanAPIError turns `API error: {"error":"model 'x' not found"}` into
// `model 'x' not found`; other errors pass through unchanged.
func cleanAPIError(err error) error {
	msg := err.Error()
	i := strings.Index(msg, "{")
	if !strings.HasPrefix(msg, "API error:") || i < 0 {
		return err
	}
	var body struct {
		Error string `json:"error"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(msg[i:])), &body) != nil || body.Error == "" {
		return err
	}
	return errors.New(body.Error)
}
