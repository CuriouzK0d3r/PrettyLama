# 🦙 PrettyLama

[![CI](https://github.com/CuriouzK0d3r/PrettyLama/actions/workflows/ci.yml/badge.svg)](https://github.com/CuriouzK0d3r/PrettyLama/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/CuriouzK0d3r/PrettyLama.svg)](https://pkg.go.dev/github.com/CuriouzK0d3r/PrettyLama)
[![Go Report Card](https://goreportcard.com/badge/github.com/CuriouzK0d3r/PrettyLama)](https://goreportcard.com/report/github.com/CuriouzK0d3r/PrettyLama)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

A polished terminal chat client for [Ollama](https://ollama.com), written in Go
with [Bubble Tea](https://github.com/charmbracelet/bubbletea),
[Lip Gloss](https://github.com/charmbracelet/lipgloss), and
[Bubbles](https://github.com/charmbracelet/bubbles).

It renders streaming responses with markdown, supports local and cloud models,
web search with optional summarization, persistent sessions, themes, and an
animated llama mascot that reacts to your conversation.

<!-- Demo: record with `vhs docs/assets/demo.tape` (see the comments in that
     file), commit docs/assets/demo.gif, then uncomment the next line.
![PrettyLama demo](docs/assets/demo.gif)
-->

> **Docs:** the full [user guide](docs/user-guide.md) covers every command,
> key binding and setting; [architecture.md](docs/architecture.md) explains
> how the app is built and how to extend it. The sections below are the
> quick reference.

## Features

- **Model management** — `/pull <model>` streams a download with a live
  progress bar (esc cancels), `/delete` removes a local model after a
  one-key confirmation, `/show [model]` prints family, quantization and
  parameter details, `/ps` lists the models currently loaded in the
  server's memory with RAM/VRAM use and keep-alive expiry, and `/usage`
  totals prompt/output tokens for the session
- **Sampling controls** — `/temp`, `/top-p`, `/top-k`, `/seed`,
  `/num-predict` and `/repeat-penalty` tune generation per chat and persist;
  the status bar shows a live **context gauge** (rough token estimate vs.
  the auto-compact threshold)
- **Multiline composer** — `shift+enter` inserts a newline while `enter`
  still sends; long and multi-paragraph prompts stay readable while typing
- **Voice mode** (`ctrl+v`) — push-to-talk conversation, Gemini Live style:
  **hold `space` and talk; release to send.** Your speech is transcribed
  locally with [whisper.cpp](https://github.com/ggml-org/whisper.cpp), the
  reply streams as usual **and is spoken aloud sentence-by-sentence** while it
  generates, then the llama listens again automatically. Holding `space`
  while it speaks barges in (stops speech and generation); `esc` stops
  generation and speech
- **Streaming chat** with rich markdown rendering (headings, lists, tables,
  blockquotes, fenced code blocks, inline bold/italic/code)
- **Agent mode** (`/agent` or `ctrl+a`) — turn PrettyLama into a coding agent: the model
  can call read-only tools (`read_file` with line ranges, `list_files`,
  `grep_files`, `glob`, `file_info`, `git_status`, `git_diff`,
  `git_diff_staged`, `git_log`, `git_show`, `git_branch`, `web_search`,
  `fetch_url`) to inspect the project it was launched in, and
  mutating tools (`write_file`, `edit_file`, `run_command`, `todo_write`,
  `git_add`, `git_commit`, `git_push`)
  that pause at an approval prompt with a diff preview before touching
  anything (`y` once, `a` this tool for the session, `A` auto-approve all,
  `n` denies, `esc` aborts the run;
  `/agent undo [all]` reverts the last write (or every write), `/agent
  policy` tunes the gate). Tools run automatically and their results stream
  into the transcript. Requires a tool-capable Ollama model.
- **MCP servers** — connect [Model Context Protocol](https://modelcontextprotocol.io)
  stdio servers from `config.json`; their tools join the agent toolkit as
  `mcp_<server>_<tool>` and every remote call passes the approval gate.
  `/mcp` shows status, `/mcp tools` lists the tools, `/mcp reload`
  reconnects.
- **Reasoning display** — models with a `thinking` phase (e.g. `deepseek-r1`)
  show their reasoning live in a dimmed block; disable it with `/nothink` (and
  re-enable with `/think`)
- **Model picker** with live filtering, grouped into local vs. cloud models
- **Web search** (`/search`) via the Ollama API, with `-s` summarization;
  the key comes from `OLLAMA_API_KEY` or `/apikey` (saved in config.json,
  env wins)
- **File attachments** (`/file`) — attach markdown, txt, code, csv and other
  text files, PDFs and Word documents (.docx — text is extracted
  automatically), or images (png, jpg, gif, webp) for vision models; review
  them in a tray, remove with `ctrl+x`,
  `/detach` (by tray number, file name, or all at once), or the numbered
  keys `1`–`9`/`0` right inside the file browser, and send together with
  your prompt. `/file` with no path opens a file browser,
  where `/` starts a **fuzzy search** over the whole subtree so you
  can find files without digging through folders. Typing `@` in the
  composer pops up the same fuzzy list over the current directory
  subtree — `↑↓` to select, `enter`/`tab` to attach, `esc` to dismiss
- **In-terminal image rendering** — attached images are drawn inline in the
  chat transcript as colored half blocks (truecolor, degrading gracefully
  to 256-color terminals)
- **System prompts** (`/system`) for per-session instructions
- **Sessions** — save (`/save [title]` names it, a missing title derives
  from the first user message), browse (`/sessions`) with a `/` fuzzy
  search over titles and content, restore, pin (`p`, pinned sessions
  survive the history cap) and delete; the cap defaults to 20 and is
  configurable via `history_limit` in `~/.prettylama/config.json`
- **Transcript export** — click the `save as .md` chip under any response
  to export that reply, or `/export [name]` writes the whole conversation
  (tool runs, search blocks, attachments included) to
  `~/.prettylama/saves/<name>.md`
- **Context management** — `/compact [n]` previews what will be summarized
  (message range + estimated tokens) and asks for confirmation before
  replacing the span with a `[compact context]` block; auto-compact runs
  past ~24k estimated tokens; `/ctx` / `/ctx keep` set the context window
  and model keep-alive
- **Queued follow-ups** — keep typing while the model streams: `enter`
  queues the follow-up (a `⏳ n queued` chip tracks it) and it sends
  automatically as soon as the reply finishes; `esc` keeps the queue
  untouched
- **Stream auto-resume** — a dropped connection mid-reply is retried
  automatically: the partial text is re-sent as the assistant turn so the
  model continues where it stopped (2 attempts, then the partial is kept)
- **Clipboard image paste** — `/paste` or `alt+ctrl+v` attaches the image
  on your clipboard (screenshot → vision model without touching a file);
  macOS, Linux (Wayland/X11) and Windows are supported, and pasted images
  are stored under `~/.prettylama/paste/` so restored sessions find them
- **Command history** (`ctrl+↑` / `ctrl+↓`), **regenerate** (`ctrl+r`) and
  **transcript search** (`ctrl+f`) — jump to any line in the conversation;
  the found term stays highlighted in the transcript after the jump
- **Copy** the last reply to the clipboard (`ctrl+y`)
- **Stop generation** mid-stream with `esc`
- **7 themes** — 5 dark (ocean, sunset, forest, cyberpunk, retro) + 2 light
  (dawn, frost) — `ctrl+t` cycles; `/theme <name>` selects
- **Centered overlays** — help (`ctrl+h`), saved sessions (`/sessions`) and
  agent approvals float above the live chat on a dimmed backdrop and scroll
  with `↑↓`/`pgup`/`pgdn` instead of replacing the screen
- **Command palette** (`ctrl+p`) — fuzzy menu over slash commands and common
  actions; enter runs, or fills the composer with a command skeleton
  (`/search `, `/pull `) so you can complete the arguments
- **Multiline composer** that auto-grows from 3 to 6 lines while you type
- **Persistent preferences** (theme, last model, system prompt, search count)

## Requirements

- [Ollama](https://ollama.com/download) running (default `http://localhost:11434`)
- Go 1.26+ to build from source
- Voice mode: [ffmpeg](https://ffmpeg.org) for the microphone and
  [whisper.cpp](https://github.com/ggml-org/whisper.cpp) for local
  transcription (`brew install ffmpeg whisper-cpp`). Spoken replies use
  the platform TTS: macOS `say` (built-in), Linux `espeak-ng` / `espeak` /
  `flite` (install whichever you prefer), or Windows SAPI speech via
  PowerShell. Without any of these, voice mode still dictates — replies
  just stay silent. The default whisper model (~190 MB) and
  voice-activity detector are downloaded automatically to
  `~/.prettylama/voice/` on first use

## Install

**Prebuilt binaries** for macOS, Linux and Windows (amd64 and arm64) are
attached to every [release](https://github.com/CuriouzK0d3r/PrettyLama/releases):
download the archive for your platform, extract it, and put `prettylama` on
your `PATH`. `checksums.txt` lists the SHA-256 of each archive.

**With Go:**

```sh
go install github.com/CuriouzK0d3r/PrettyLama/cmd/prettylama@latest
prettylama
```

`go install` puts the binary in `$(go env GOPATH)/bin`; make sure that's on
your `PATH`. To build from a checkout instead:

```sh
git clone https://github.com/CuriouzK0d3r/PrettyLama.git
cd PrettyLama
go build -o prettylama ./cmd/prettylama
./prettylama
```

## Usage

```sh
prettylama                          # open the TUI (resumes your last model)
prettylama -m qwen3                 # open the TUI with a specific model
prettylama --host 192.168.1.50      # use another Ollama server

prettylama -p "explain goroutines in one paragraph"      # answer once, print, exit
git diff | prettylama -p "write a commit message for this"
prettylama -p "summarize" < notes.md
```

| Flag | Meaning |
| --- | --- |
| `-m`, `--model <name>` | model to use; the `:latest` tag is optional (default: the last model you picked) |
| `--host <addr>` | Ollama server for this run, e.g. `192.168.1.50`, `host:11434` or `https://host`; beats `OLLAMA_HOST`, `PRETTYLAMA_BASE_URL` and `/remote` |
| `-p`, `--prompt <text>` | answer non-interactively: the reply streams to stdout and the program exits |
| `-s`, `--system <text>` | system prompt for `-p` (default: your saved `/system` prompt) |
| `-v`, `--version` | print the version |
| `-h`, `--help` | show help |

With `-p`, or when input is piped or redirected, PrettyLama answers once
without opening the TUI. Piped input is sent along with the `-p`
instruction, so `cmd | prettylama -p "..."` works like a filter. Replies go
to stdout and errors to stderr: the exit code is 1 on errors and 130 when
interrupted. Your saved sampling settings, context size and `/nothink`
apply here too, and thinking models' reasoning is not printed.

### Choosing a server

Ollama is auto-detected at `localhost:11434`. To point at a remote or
non-default server, pass `--host` or set either:

```sh
export OLLAMA_HOST=192.168.1.50:11434   # Ollama's own convention
# or
export PRETTYLAMA_BASE_URL=http://192.168.1.50:11434
```

Or switch servers at runtime with `/remote` — e.g. `/remote 192.168.1.50`,
`/remote myserver.local:11434`, or `/remote https://ollama.example.com`. The
setting persists in `~/.prettylama/config.json` and survives restarts, but
explicit environment variables always take precedence at startup. Switching
reloads the model list from the new server (a soft notice is shown when an
environment variable would override the saved server on the next launch).

If the configured server can't be reached, the connection-error screen doubles
as a host prompt: type a new host (or `/remote <host>`, or `/remote reset`)
and press enter to switch without restarting — `esc` continues to the model
picker, where typing `/remote <host>` into the filter box works too.

## Key bindings

| Key | Action |
| --- | --- |
| `enter` | send message / run slash command (queues a follow-up while a reply streams) |
| `shift+enter` | new line in the composer |
| `esc` | stop generation (or go back) |
| `ctrl+a` | toggle agent mode |
| `ctrl+l` | toggle plan mode (planning + Markdown mirror) |
| `ctrl+v` | toggle voice mode |
| `space` | hold to talk, release to send · barge in (voice mode) |
| `ctrl+r` | regenerate the last reply |
| `ctrl+y` | copy last reply to clipboard |
| `ctrl+g` | toggle mouse text selection |
| `ctrl+↑` / `ctrl+↓` | previous / next prompt |
| `ctrl+f` | search the chat transcript (jump to match, highlighted) |
| `@` | attach file from the current directory (fuzzy popup) |
| `ctrl+x` | remove last pending attachment |
| `alt+ctrl+v` | paste the clipboard image into the attachment tray |
| `ctrl+n` | new chat |
| `ctrl+j` | open model picker |
| `ctrl+s` | save current session |
| `ctrl+t` | cycle theme |
| `ctrl+u` | clear input |
| `tab` | autocomplete `/` command |
| `ctrl+p` | command palette (fuzzy over commands + actions) |
| `↑` `↓` `pgup` `pgdn` / wheel | scroll chat · scroll open overlays |
| `click` on `save .md` | export that response as markdown |
| `ctrl+h` | toggle help |
| `ctrl+c` | quit |

## Slash commands

| Command | Description |
| --- | --- |
| `/model [name]` | switch model (no arg opens the picker) |
| `/theme [name]` | switch theme (no arg cycles) |
| `/system [msg]` | set/clear the system prompt |
| `/search [-n N] [-s] query` | web search; `-s` summarizes with the model |
| `/pull <model>` | download a model (e.g. `/pull llama3.2:3b`) with a progress bar; `esc` cancels |
| `/delete <model>` | remove a locally pulled model (confirms with `y`) |
| `/show [model]` | print model details (family, quantization, parameters, capabilities) |
| `/ps` | list models loaded in the server's memory (RAM/VRAM use, keep-alive expiry) |
| `/version` | show the PrettyLama build and the connected server's version |
| `/mcp [reload·tools]` | MCP server status, reconnect, list model-facing tool names |
| `/usage [reset]` | session token totals (`prompt`/`output`); `reset` clears them |
| `/temp <0–2>` · `/top-p <0–1>` | sampling: temperature and nucleus cutoff (`reset` restores defaults) |
| `/top-k <n>` · `/seed <n>` | sampling: top-k and deterministic seed |
| `/num-predict <n>` · `/repeat-penalty <1–2>` | output cap and repetition penalty |
| `/file [path]` | attach a text file, PDF, Word document (.docx), or image to your next message (no path opens a file browser; press `/` in the browser to fuzzy-search) |
| `/detach [n·name·all]` | remove pending attachments — no arg lists them; `2` removes tray #2; `report` matches by name (fuzzy); `all` clears |
| `/remote [host]` | switch Ollama server (bare hosts default to port 11434; `reset` returns to localhost) — also accepted on the connection-error screen and in the model picker's filter box |
| `/apikey [key·clear]` | save/clear the web-search key in config.json (never displayed; `OLLAMA_API_KEY` still wins when set) |
| `/sessions` · `/history` | browse saved sessions — `/` fuzzy-searches titles and content, `p` pins (pinned sessions survive the history cap) |
| `/save [title]` | save current session (a missing title derives from the first user message) |
| `/export [name]` | save the whole conversation to `~/.prettylama/saves/<name>.md` |
| `/paste` | attach the image on your clipboard (also `alt+ctrl+v`) |
| `/copy` | copy last reply |
| `/select` | toggle mouse text selection |
| `/think` · `/nothink` | enable / disable the model's thinking (reasoning) phase |
| `/agent [on·off]` | toggle coding-agent mode; `undo [all]` reverts the last write (or all), `rounds <n>` raises the tool-round cap, `timeout <s>` raises the run_command cap, `policy ask·always·never` sets approvals |
| `/plan [on·off·save]` | plan mode: the agent plans with `todo_write` and the checklist is mirrored to a Markdown file in `~/.prettylama/saves/` |
| `/ctx [n]` | context window in tokens via `options.num_ctx` (bare shows current) |
| `/ctx keep <min\|0\|-1>` | how long the model stays loaded (0 = unload now, -1 = forever) |
| `/compact [n·status·--on·--off]` | preview, then summarize the transcript into a `[compact context]` block — `n` keeps the last n turns verbatim; `y` confirms, `n`/`esc` cancels; `--on/--off` toggle auto-compact; `--status` shows the estimate |
| `/voice [opts]` | toggle voice mode; `voice <name>`, `rate <wpm>`, `model <path>` configure it |
| `/clear` · `/new` | start a new chat |
| `/models` | open the model picker |
| `/help` | toggle help |
| `/quit` · `/exit` | quit |

## Environment variables

| Variable | Purpose |
| --- | --- |
| `OLLAMA_HOST` | Ollama server (`host:port` or full URL) |
| `PRETTYLAMA_BASE_URL` | explicit server URL (overrides `OLLAMA_HOST`) |
| `OLLAMA_API_KEY` | web-search key for `/search` (or set it with `/apikey <key>` — the env var wins when both exist) |
| `PRETTYLAMA_SEARCH_RESULTS` | default result count for `/search` (1–10) |
| `PRETTYLAMA_VOICE_INPUT` | override the ffmpeg mic input for voice mode (e.g. `:1` on macOS, a pulse source on Linux) |

The `PRETTYLAMA_` variables were spelled `PRETTYLLAMA_` in early builds; the
old spelling is still read as a fallback.

## Configuration & data

Preferences and sessions live in `~/.prettylama/`:

- `config.json` — theme, last model, system prompt, search count, voice
  settings (voice name, rate, model), agent settings (mode, approval policy,
  round cap, command timeout), `mcp_servers` (MCP server commands),
  context settings (`num_ctx`, `keep_alive`), sampling
  parameters (`temperature`, `top_p`, `top_k`, `seed`, `num_predict`,
  `repeat_penalty`), the auto-compact toggle, `history_limit`
  (saved-session cap, default 20) and the `/apikey` web-search key
  (owner-only permissions: the file is written 0600)
- `history.json` — saved sessions with titles and pin flags (pinned ones
  always survive the cap)
- `voice/` — auto-downloaded whisper models for voice mode
- `saves/` — exported responses and `/export` transcripts
- `paste/` — clipboard images attached with `/paste`

Writes are atomic (temp file + rename), so an interrupted write won't corrupt
your data.

## Voice mode

Press `ctrl+v` (or run `/voice`) to switch the input line for a voice bar and
talk to the llama push-to-talk:

1. **hold `space` and talk** (a pulsing mic + timer shows the capture); **let
   go to send** — terminals do not report key releases, so the release is
   detected from the key-repeat stream (within a few tenths of a second)
2. ffmpeg captures the microphone as 16 kHz audio; whisper.cpp transcribes
   it locally — nothing leaves your machine
3. the transcript becomes a normal chat message and the reply streams into
   the transcript as usual
4. finished sentences are spoken aloud as they arrive (macOS `say`,
   Linux `espeak-ng`/`espeak`/`flite`, Windows SAPI via PowerShell), with
   markdown stripped for natural speech — code blocks are skipped and the
   model's thinking phase stays silent
5. when the llama finishes speaking it listens again automatically

Holding `space` while the llama is talking barges in (stops speech and
generation, starts a fresh capture); `esc` discards a recording or
interrupts without re-listening; `ctrl+v` leaves voice mode. Recordings are
capped at 2 minutes.

Tuning:

- `/voice voice <name>` — pick a TTS voice (`/voice voice Samantha` on
  macOS, `en-us` with espeak-ng on Linux); list installed voices with
  `say -v ?` (macOS) or `espeak-ng --voices` (Linux). The rate is words
  per minute everywhere
- `/voice rate <wpm>` — speech rate (roughly 50–500, default ~175)
- `/voice model <path>` — use any whisper.cpp ggml model (e.g. a
  multilingual `ggml-small.bin`); `reset` returns to the default English
  base model, which is downloaded automatically on first use

All three persist in `~/.prettylama/config.json`. If the microphone needs to
be selected explicitly, set `PRETTYLAMA_VOICE_INPUT` (an ffmpeg input
specifier such as `:1`).

**Transcription accuracy.** Three things improve it out of the box: the
default model is the quantized English *small* model (~190 MB, roughly half
the word error of the base model), a Silero voice-activity detector (~0.9 MB,
auto-downloaded) drops background noise instead of hallucinating words for
it, and your most recent message is fed to whisper as a prompt so it
recognises topic vocabulary. If quality still isn't enough, switch models:

| `/voice model <name>` | Size | Notes |
| --- | --- | --- |
| `tiny.en` · `base.en` | 31–57 MB | fastest, least accurate |
| `small.en` | 181 MB | default |
| `medium.en` | 514 MB | noticeably better on accents/noise |
| `turbo` | 548 MB | large-v3-turbo, best accuracy, **multilingual** (language auto-detected) |

Multilingual speech needs a multilingual model — English-only `.en` models
will mangle anything else, so use `/voice model turbo` for non-English input.

Attachments: text files are stored inline (capped at 32 KB, larger files are
truncated), so saved sessions stay self-contained. PDFs are extracted to text
at attach time (capped at 20 MB) and then stored inline like text files —
scanned, image-only PDFs have no extractable text and are rejected. Images
are stored as metadata only — the file is re-read from disk when the session
continues, and `history.json` never contains base64 blobs.

## Notes on the file browser

`/file` with no path opens a file browser. Beyond directory navigation it has
a fuzzy finder: press `/`, type a few letters, and it ranks attachable files
from the whole subtree below the current directory (an ordered-subsequence
match, fzf-style — `ap` finds `app.go` and also `src/ui/app.go`, with exact
name matches first). `enter` attaches the highlighted match and the browser
stays open, so several files can be attached in one trip. The scan covers
everything /file accepts — text files, PDFs, Word documents (.docx), and
images — skips hidden entries, `node_modules`, and macOS `Library` trees,
and is capped so huge home directories stay responsive.

The browser also detaches: the pending tray at the bottom mirrors the chat
tray with numbered chips, so while browsing, `1`–`9` remove the matching
attachment and `0` clears the tray — no need to return to the chat first.

## Agent mode

Toggle with `/agent` (or `/agent on` / `/agent off`). The model gets a
toolkit whose file tools are jailed to the directory PrettyLama was launched
in (symlinks are resolved, so a link can't point a read or write outside it).
Shell commands are **not** sandboxed: see
[What the approval gate does and doesn't protect](#what-the-approval-gate-does-and-doesnt-protect).

Read-only tools run without asking: `read_file` (with optional
`offset`/`limit` line ranges for big files), `list_files`, `grep_files`
(regex content search with an optional `include` glob), `glob` (`**` spans
directories), `file_info`, `git_status`, `git_diff`, `git_diff_staged`,
`git_log`, `git_show <ref>` (one commit's full diff; the ref is validated
against a strict character class), `git_branch`, `web_search` (uses the
same `OLLAMA_API_KEY` as `/search`), and `fetch_url` (fetches a public web
page as text; internal/private addresses are refused).

Mutating tools pause the run at an approval card showing a colorized diff
(`write_file`, `edit_file`), the raw command (`run_command`, `git_add`,
`git_commit`, `git_push`), or the proposed checklist (`todo_write`):

- `y` — approve this call
- `a` — approve this tool for the rest of the session
- `A` `A` — auto-approve everything until you quit. The first `A` only
  arms it (the hint line turns into a warning); press `A` again to confirm,
  or any other key to cancel. It runs the current call and any queued ones
  without further prompts, is **never saved**, and a `⚠ auto-approve` chip
  stays in the mode bar while it's on. `/agent policy ask` turns prompts
  back on.
- `n` — deny; the model is told and can adjust course
- `esc` — abort the whole run (nothing is changed)

Tuning:

- `/agent policy ask|always|never` — approval default (`ask` prompts every
  mutating call; `always` and `never` both skip all prompts — with care).
  Unlike `A A`, this is saved in `config.json` and applies to future
  sessions too; the `⚠ auto-approve` chip shows whenever prompts are off.
- `/agent rounds <n>` — raise the tool-round cap (default 8) for models that
  need longer chains.
- `/agent timeout <seconds>` — the `run_command` cap (default 30 s, max
  3600 s) — raise it for builds and test suites; timed-out commands report
  `(timed out after …)` and their partial output is kept.
- `/agent undo [all]` — revert the last approved write, or every write of
  recent runs at once.

Git operations the agent proposes are deliberately conservative:
`git_commit` never stages anything itself and never passes `--no-verify`
(your hooks run); `git_push` cannot force-push — every argument is
validated against a fixed character class, so no flag can be smuggled into
the command.

### Plan mode

`/plan` (or `ctrl+l`) turns on plan mode: the agent is instructed to lay out its work as a
`todo_write` checklist *before* mutating anything, and the checklist is
mirrored to `~/.prettylama/saves/plan-<timestamp>.md` — written on the first
planning call and rewritten in place as steps complete, so the file always
reflects the live state of the run (front matter carries the model and
`progress: done/total`). `/plan save` rewrites the file manually, `/plan
off` stops mirroring. The flag persists across launches.

`run_command` runs with a 30 s timeout (configurable via `/agent timeout`,
up to 1 h) and truncated output.

### What the approval gate does and doesn't protect

- **File tools** (`read_file`, `write_file`, `edit_file`, `git_add`, …) are
  confined to the project directory. Absolute paths, `..` and symlinks that
  lead outside (including through directories that don't exist yet, and
  broken links) are refused.
- **`run_command` is not sandboxed.** An approved command runs as you, with
  your full permissions, through your shell — it can read or change
  anything you can. A small deny-list refuses a few obviously destructive
  patterns (`rm -rf /`, `sudo`, `mkfs`, …), but it is a seatbelt against
  accidents, **not a security boundary**: quoting, variables or a script
  file trivially get around it. **Read every command before approving it**,
  and prefer `y` over `a`/`A` for `run_command`.
- **MCP tools** run inside their server process with whatever access that
  server has; PrettyLama gates the call, not what the server does with it.
- **Auto-approve** (`A A`, or `/agent policy always|never`) removes the only
  human check. Use it only in throwaway checkouts or containers.
- Models can be steered by text they read — a file, a web page from
  `fetch_url`, a search result. Treat a run that read untrusted content
  with extra suspicion before approving what it proposes.

## MCP servers

PrettyLama can be a [Model Context Protocol](https://modelcontextprotocol.io)
client, so the agent can use tools from the wider MCP ecosystem. Add servers
to `~/.prettylama/config.json` and restart (or `/mcp reload`):

```json
"mcp_servers": {
  "notes": {
    "command": "npx",
    "args": ["-y", "@modelcontextprotocol/server-everything"],
    "env": { "TOKEN": "optional" },
    "dir": "/optional/working/dir"
  }
}
```

Servers are stdio servers: PrettyLama spawns the command, performs the
`initialize` handshake, and lists its tools. Each tool reaches the model as
`mcp_<server>_<tool>` (sanitized, capped at 64 chars, with a numeric suffix
if two names collide) and its JSON Schema becomes the tool's parameters.

- Servers connect **lazily** — when agent mode turns on, at launch if agent
  mode was restored from config, or explicitly with `/mcp reload`. Nothing
  is spawned while you are just chatting.
- **Every MCP tool asks for approval** (the client cannot know whether a
  remote tool is read-only), with the server, tool and pretty-printed
  arguments on the approval card. `y/a/A/n/esc` work exactly like built-in
  tools.
- `/mcp` lists configured servers and their connection state; `/mcp tools`
  lists the model-facing tool names; `/mcp reload` reconnects (useful after
  editing config or when a server crashes). Server stderr is captured for
  diagnostics.
- Tool calls are bounded by a 60 s timeout; output is truncated like other
  tool results.
- Servers stay running until you quit (`ctrl+c` / `/quit`) or reload.

Only stdio transport is supported today (not HTTP/SSE).

## Notes on images

Images are sent via the Ollama chat API's `images` field, so they need a
vision-capable model (llava, llama3.2-vision, qwen2.5-vl, gemma3, minicpm-v,
moondream, ...). PrettyLama shows a soft warning when you attach an image
while a text-only model is active, but lets you send anyway. Images are
re-read from disk on every turn (required by the API) and capped at 20 MB.

Attached images are also rendered directly in the chat transcript using
half-block characters — two pixel rows per terminal cell — with truecolor
escape sequences (or the nearest 256-color palette entry on terminals
without truecolor support). Transparent pixels are composited over the chat
bubble background. Renders are cached per file, so scrolling a conversation
full of images stays fast.

## Development

```sh
go build ./...      # build
go vet ./...        # static analysis
go test ./...       # run tests
go test -race ./... # run tests with the race detector
```

CI (`.github/workflows/ci.yml`) runs build, vet, a formatting check and
`go test -race ./...` on Linux, macOS and Windows for every push and PR, plus
a short fuzzing pass over the agent's safety checks. To fuzz one locally:

```sh
go test ./ui -run '^$' -fuzz '^FuzzResolveAgentPath$' -fuzztime 1m
```

To stamp a version into the binary (shown by `/version`):

```sh
go build -ldflags "-X github.com/CuriouzK0d3r/PrettyLama/version.Version=$(git describe --tags --always)" -o prettylama ./cmd/prettylama
```

To build release archives locally the way CI does (output in `dist/`):

```sh
goreleaser release --snapshot --clean
```

Pushing a `v*` tag runs `.github/workflows/release.yml`, which tests the code
and publishes the archives and checksums to a GitHub release.

To re-record the README demo GIF with [VHS](https://github.com/charmbracelet/vhs)
(needs a running Ollama):

```sh
DEMO_MODEL=llama3.2 vhs docs/assets/demo.tape
```

To dump ASCII screenshots of every screen for visual review:

```sh
DUMP_SCREENS=1 DUMP_DIR=/tmp/prettylama-screens go test ./ui -run TestDumpScreens
```

## Contributing

Bug reports, ideas and pull requests are welcome — see
[CONTRIBUTING.md](CONTRIBUTING.md). For security issues, please follow
[SECURITY.md](SECURITY.md) instead of opening a public issue.

## License

PrettyLama is released under the [MIT License](LICENSE).

PrettyLama is an independent project and is not affiliated with or endorsed
by Ollama.
