// Command prettylama is a terminal chat client for Ollama.
//
// With no arguments it opens the full-screen TUI. With -p, or with input
// piped on stdin, it answers once and prints the reply to stdout:
//
//	prettylama -p "explain goroutines in one paragraph"
//	git diff | prettylama -m qwen3 -p "write a commit message for this"
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"github.com/CuriouzK0d3r/PrettyLama/internal/env"
	"github.com/CuriouzK0d3r/PrettyLama/internal/oneshot"
	"github.com/CuriouzK0d3r/PrettyLama/ollama"
	"github.com/CuriouzK0d3r/PrettyLama/storage"
	"github.com/CuriouzK0d3r/PrettyLama/ui"
	"github.com/CuriouzK0d3r/PrettyLama/version"

	tea "github.com/charmbracelet/bubbletea"
)

const usage = `PrettyLama — a terminal chat client for Ollama.

Usage:
  prettylama [flags]                 open the interactive TUI
  prettylama -p "<prompt>" [flags]   answer once and print the reply
  <command> | prettylama [-p "<instruction>"] [flags]
                                     answer once about piped input

Flags:
  -m, --model <name>   model to use (default: the last model you picked)
      --host <addr>    Ollama server, e.g. 192.168.1.50:11434 or https://host
                       (overrides OLLAMA_HOST, PRETTYLAMA_BASE_URL and /remote)
  -p, --prompt <text>  answer this prompt non-interactively
  -s, --system <text>  system prompt for -p (default: the saved /system prompt)
  -v, --version        print the version and exit
  -h, --help           show this help

Docs: https://github.com/CuriouzK0d3r/PrettyLama
`

// runTUI starts the interactive app; tests replace it.
var runTUI = func(model string) error {
	app := ui.NewApp()
	if model != "" {
		app.PreferModel(model)
	}
	p := tea.NewProgram(app, tea.WithAltScreen(), tea.WithMouseCellMotion())
	_, err := p.Run()
	return err
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, stdinIsPiped(), os.Stdout, os.Stderr))
}

// stdinIsPiped reports whether stdin carries input to read: a pipe
// (`cmd | prettylama`) or a redirected file (`prettylama < notes.md`).
func stdinIsPiped() bool {
	fi, err := os.Stdin.Stat()
	return err == nil && isInputMode(fi.Mode())
}

// isInputMode accepts only pipes and regular files. Terminals are
// interactive, and other kinds (sockets, /dev/null and other devices) are
// what schedulers, CI runners and agent harnesses hand a process when they
// have nothing to send: reading those to EOF would block forever.
func isInputMode(m os.FileMode) bool {
	return m&os.ModeNamedPipe != 0 || m.IsRegular()
}

func run(args []string, stdin io.Reader, piped bool, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("prettylama", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	var model, host, prompt, system string
	var showVersion bool
	fs.StringVar(&model, "model", "", "")
	fs.StringVar(&model, "m", "", "")
	fs.StringVar(&host, "host", "", "")
	fs.StringVar(&prompt, "prompt", "", "")
	fs.StringVar(&prompt, "p", "", "")
	fs.StringVar(&system, "system", "", "")
	fs.StringVar(&system, "s", "", "")
	fs.BoolVar(&showVersion, "version", false, "")
	fs.BoolVar(&showVersion, "v", false, "")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stdout, usage)
			return 0
		}
		fmt.Fprintf(stderr, "prettylama: %v\n\n%s", err, usage)
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "prettylama: unexpected argument %q (quote the prompt: -p \"...\")\n", fs.Arg(0))
		return 2
	}
	if showVersion {
		fmt.Fprintf(stdout, "prettylama %s\n", version.Version)
		return 0
	}

	if host != "" {
		u, err := ollama.ParseBaseURL(host)
		if err != nil {
			fmt.Fprintf(stderr, "prettylama: --host: %v\n", err)
			return 2
		}
		ollama.BaseURL = u
		// The app treats an explicit environment variable as the highest
		// priority (above a server saved with /remote); --host joins it there.
		os.Setenv(env.Name("BASE_URL"), u)
	}

	setFlags := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { setFlags[f.Name] = true })
	promptSet := setFlags["p"] || setFlags["prompt"]

	if !promptSet && !piped {
		if system != "" {
			fmt.Fprintln(stderr, "prettylama: --system only applies with -p; use /system inside the TUI")
			return 2
		}
		if err := runTUI(model); err != nil {
			fmt.Fprintf(stderr, "PrettyLama %s crashed: %v\n", version.Version, err)
			return 1
		}
		return 0
	}

	var input string
	if piped {
		b, err := io.ReadAll(stdin)
		if err != nil {
			fmt.Fprintf(stderr, "prettylama: reading stdin: %v\n", err)
			return 1
		}
		input = string(b)
	}

	cfg, err := storage.LoadConfig()
	if err != nil || cfg == nil {
		cfg = &storage.Config{}
	}
	if model == "" {
		model = cfg.LastModel
	}
	if !setFlags["s"] && !setFlags["system"] {
		system = cfg.SystemPrompt
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	err = oneshot.Run(ctx, oneshot.Request{
		Model:   model,
		Prompt:  prompt,
		Input:   input,
		System:  system,
		NoThink: cfg.NoThink,
		Options: oneshot.OptionsFromConfig(cfg),
	}, stdout)
	switch {
	case err == nil:
		return 0
	case errors.Is(err, context.Canceled):
		return 130
	default:
		fmt.Fprintf(stderr, "prettylama: %s\n", strings.TrimSpace(err.Error()))
		return 1
	}
}
