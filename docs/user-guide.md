# PrettyLama User Guide

PrettyLama is a polished terminal chat client for [Ollama](https://ollama.com),
written in Go with Bubble Tea. This guide covers installation, everyday use,
configuration, and every command and key binding.

For how the app is built internally, see [architecture.md](architecture.md).

---

## Contents

1. [Installation](#installation)
2. [First run](#first-run)
3. [Chatting](#chatting)
4. [Composer](#composer)
5. [Models](#models)
6. [Context & sampling](#context--sampling)
7. [Sessions, history & export](#sessions-history--export)
8. [Files & images](#files--images)
9. [Web search](#web-search)
10. [Agent mode](#agent-mode)
11. [Plan mode](#plan-mode)
12. [MCP servers](#mcp-servers)
13. [Skills](#skills)
14. [Voice mode](#voice-mode)
15. [Configuration & data](#configuration--data)
16. [Environment variables](#environment-variables)
17. [Slash command reference](#slash-command-reference)
18. [Key binding reference](#key-binding-reference)
19. [Troubleshooting](#troubleshooting)

---

## Installation

Requirements:

- [Ollama](https://ollama.com/download) running on `http://localhost:11434` by default
- Go 1.26+ to build from source
- Voice mode additionally needs [ffmpeg](https://ffmpeg.org) and
  [whisper.cpp](https://github.com/ggml-org/whisper.cpp)
  (`brew install ffmpeg whisper-cpp`); spoken replies use the platform
  TTS — macOS `say`, Linux `espeak-ng`/`espeak`/`flite`, or Windows SAPI
  speech via PowerShell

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

## Command line

| Flag | Meaning |
| --- | --- |
| `-m`, `--model <name>` | open (or answer with) this model instead of the last one you used |
| `--host <addr>` | Ollama server for this run; beats `OLLAMA_HOST`, `PRETTYLAMA_BASE_URL` and `/remote` |
| `-p`, `--prompt <text>` | answer once and print the reply to stdout, without the TUI |
| `-s`, `--system <text>` | system prompt for `-p` (default: your saved `/system` prompt) |
| `-v`, `--version` / `-h`, `--help` | version / help |

Input that is piped or redirected (`git diff | prettylama -p "review"`,
`prettylama < notes.md`) is answered once too, with the `-p` text as the
instruction. If `--model` names a model the server doesn't have, the TUI
opens the model picker and says so.

## First run

On startup PrettyLama connects to Ollama (auto-detected at
`localhost:11434`), loads the model list, and drops you into the model
picker. If the server can't be reached, the error screen doubles as a host
prompt — type a new host and press enter. You can also switch servers any
time with `/remote <host>` (bare hosts default to port 11434), or
`/remote reset` to return to localhost. The setting persists, and
environment variables always win over the saved value.

Prefer a cloud model? Ollama cloud models appear in the picker next to
local ones, grouped by "local models" / "cloud models".

## Chatting

Type a prompt and press `enter`. The reply streams in with live markdown
rendering: headings, lists, tables, blockquotes, fenced code with syntax
highlighting, and inline bold/italic/code. Models with a reasoning phase
(e.g. `deepseek-r1`) show their thinking in a dimmed block — toggle with
`/think` and `/nothink`.

Useful mid-chat keys:

- `esc` stops generation
- keep typing while the model streams — `enter` queues the follow-up (a
  `⏳ n queued` chip tracks it) and it sends automatically when the reply
  finishes; `esc` stops the reply and keeps the queue untouched
- if the connection drops mid-reply, PrettyLama retries automatically:
  the partial text is re-sent so the model continues where it stopped
  (2 attempts, then the partial reply is kept and the error shown)
- `ctrl+r` regenerates the last reply
- `ctrl+y` copies the last reply to the clipboard
- `ctrl+f` searches the transcript: type a term, every match is listed
  with the term highlighted — `↑↓` move between matches (the viewport
  jumps to each one), `enter` jumps and keeps the term highlighted in
  the transcript until you type again, `esc` restores where you were
- `ctrl+↑` / `ctrl+↓` recalls previous prompts
- `ctrl+n` starts a new chat
- `ctrl+j` opens the model picker
- `ctrl+t` cycles themes (or `/theme <name>`) — 5 dark + 2 light (dawn, frost)
- `ctrl+h` toggles the help panel — a centered overlay above the live chat
- `ctrl+p` opens the command palette (fuzzy over commands + actions)
- `ctrl+c` quits

Help, saved sessions and agent approvals are **centered overlays**: they
float above the chat on a dimmed backdrop, and `↑↓` / `pgup` / `pgdn` scroll
long content instead of it being cut off.

## Composer

The composer is a small multiline editor:

- `enter` sends the message (or runs a slash command)
- `shift+enter` inserts a newline, so multi-paragraph prompts stay readable
- `tab` autocompletes `/` commands
- `@` opens a fuzzy file-attach popup for the current directory subtree —
  type a few letters, `↑↓` to select, `enter`/`tab` to attach, `esc` to
  dismiss

Below the editor the status line shows the current state (streaming,
searching, ready, transient notices). The status bar at the top shows the
active model, generation speed of the last reply (tok/s), and a **context
gauge** — five cells estimating how full your context is against the
auto-compact threshold (it turns accent-colored as it fills and red once
it crosses).

## Models

The model picker (`ctrl+j`, `/models`) lists local and cloud models with
live filtering — just type to filter.

- `/pull <model>` downloads a model, e.g. `/pull llama3.2:3b` or
  `/pull qwen2.5:7b`. A dedicated screen shows the status line and a
  determinate progress bar (the overall bar is the sum of every layer
  downloading at once). `esc` cancels; on success the model list refreshes
  in the background and the model appears in the picker.
- `/delete <model>` removes a locally pulled model after a one-key
  confirmation (`y` to delete, `n`/`esc` to cancel). Cloud models are
  refused.
- `/show [model]` prints a details card: family, parameter size,
  quantization, file size, parameter count, last update and capabilities.
  Defaults to the current model.
- `/ps` lists the models currently loaded in the server's memory —
  resident size, how much of it sits on the GPU, and when the keep-alive
  expires ("unloads in 12m"). Pairs with `/ctx keep 0` (unload now) and
  `/ctx keep -1` (stay loaded forever).
- `/version` shows the PrettyLama build version (stamped at build time
  with `-ldflags`; source builds say `dev`) and the version of the
  connected Ollama server.

## Context & sampling

Every chat request can carry context and sampling settings. All of them
persist in `~/.prettylama/config.json` and apply to every request.

Context:

- `/ctx <n>` — context window (`options.num_ctx`); `/ctx 0` = server default
- `/ctx keep <minutes|0|-1>` — how long the model stays loaded:
  `0` unloads immediately, `-1` keeps it loaded forever, otherwise minutes

Sampling (bare form shows the current values; `reset` restores defaults):

| Command | Range | Maps to |
| --- | --- | --- |
| `/temp <v>` | 0–2 | `options.temperature` (0 = greedy) |
| `/top-p <v>` | 0–1 | `options.top_p` |
| `/top-k <n>` | 0+ | `options.top_k` |
| `/seed <n>` | any | `options.seed` (0 = random) |
| `/num-predict <n>` | 0+ | `options.num_predict` (cap on generated tokens) |
| `/repeat-penalty <v>` | 0–2 | `options.repeat_penalty` (1.0 = none) |

Usage accounting:

- `/usage` — cumulative prompt and output tokens for the current session
  plus the message count; `/usage reset` zeros the counters.
- Long chats: `/compact [n|keep|status|--on|--off]` previews what would be
  summarized (message range + estimated tokens), then **asks for
  confirmation** before folding the older turns into a `[compact context]`
  block — `y` confirms, `n`/`esc` cancels. `n` keeps the last n turns
  verbatim. `--on`/`--off` toggle auto-compact (runs automatically past
  ~24k estimated tokens); `--status` shows the current estimate and state.

## Sessions, history & export

- `ctrl+s` or `/save [title]` saves the current session — `/save my chat`
  names it, and a missing title is derived from the first user message
  (first ~64 characters, whitespace collapsed); restoring a session keeps
  its title for later resaves
- `/sessions` or `/history` browses saved sessions in an overlay (`↑↓`
  select, `enter` restore, `d` delete — confirmed with `y`/`n`, `esc` back).
  Each row shows the title, model, age and message count.
  - `/` starts a fuzzy search over titles, models **and message content** —
    type to filter, `backspace` edits, `enter` restores the match, `esc`
    clears the search (a second `esc` closes the modal)
  - `p` pins the selected session (📌) — pinned sessions survive the
    history trim and never count against the cap
- The history keeps the most recent 20 sessions by default; set
  `history_limit` in `~/.prettylama/config.json` to change it (pinned
  sessions are extra)
- `ctrl+n`/`/new` starts a fresh chat
- Every assistant reply has a `save as .md` chip underneath — click it to
  export that response to `~/.prettylama/saves/`
- `/export [name]` writes the **whole conversation** — user/assistant turns,
  tool runs, search blocks, attachment lists — to
  `~/.prettylama/saves/<name>.md` (default name `chat-<timestamp>`; the name
  is sanitized, `-2` suffixes avoid collisions)
- `/edit` (or `ctrl+e`) pops the last message back into the composer for
  retyping; `/agent undo` reverts agent writes

## Files & images

- `/file [path]` attaches a file to your next message; `/file` with no
  path opens a file browser. In the browser, `/` starts a fuzzy search
  over the whole subtree (fzf-style ordered-subsequence match — `ap` finds
  `app.go` and `src/ui/app.go`). Numeric keys `1`–`9`/`0` detach from the
  tray while browsing.
- Supported: text files (inline, capped at 32 KB), PDFs and Word `.docx`
  (text extracted at attach time), and images (png, jpg, gif, webp) for
  vision models such as `llava`, `llama3.2-vision`, `qwen2.5-vl`.
- Attached images render inline in the transcript as colored half blocks
  and are sent through the chat API's `images` field, so they need a
  vision-capable model (a soft warning appears otherwise).
- `@` in the composer pops up the same fuzzy search over the current
  directory subtree.
- `ctrl+x` removes the last pending attachment; `/detach` lists, removes by
  tray number, by name (fuzzy) or all at once.
- `/paste` (or `alt+ctrl+v`) grabs the image on your system clipboard and
  attaches it to your next message — screenshot something and ask about
  it without saving a file. It sends with your next prompt like any
  attachment. Capture is best-effort per platform: macOS reads the
  pasteboard via `osascript` (PNG or TIFF — screenshots land as TIFF and
  are converted automatically), Linux uses `wl-paste` (Wayland) or
  `xclip` (X11), Windows uses PowerShell. Pasted images are stored under
  `~/.prettylama/paste/` so restored sessions can still re-read them.

## Web search

`/search [-n N] [-s] query` runs an Ollama web search; results land as a
search card in the transcript. `-s` asks the model to summarize the
findings, citing sources. Requires an Ollama API key (free at
[ollama.com/settings/keys](https://ollama.com/settings/keys)) — either
export `OLLAMA_API_KEY` or run `/apikey <key>` to save it in
`~/.prettylama/config.json` (the environment variable wins when both
are set; bare `/apikey` reports whether a key is configured without ever
revealing it, `/apikey clear` removes it). The default result count comes
from `PRETTYLAMA_SEARCH_RESULTS` or the persisted `search_count`.

## Agent mode

`/agent` (or `ctrl+a`) turns PrettyLama into a coding agent: the model can
call tools to inspect the project it was launched in, then propose changes.
Read-only
tools run automatically (file reads, greps, git status/diff/log, web
search, URL fetch); mutating tools (write/edit files, run commands, git
add/commit/push) pause at an **approval card** with a colorized diff:

- `y` — approve this call
- `a` — approve this tool for the rest of the session
- `A` `A` — auto-approve everything until you quit (the first `A` arms it, the second confirms; never saved)
- `n` — deny; the model is told and can adjust
- `esc` — abort the whole run

Tuning:

- `/agent policy ask|always|never` — approval default
- `/agent rounds <n>` — raise the tool-round cap (default 8)
- `/agent timeout <seconds>` — raise the `run_command` cap (default 30 s,
  max 3600 s) for builds and test suites; partial output plus
  "(timed out after …)" is reported when the cap hits
- `/agent undo [all]` — revert the last write (or every write)

Git operations are deliberately conservative: commits never stage anything
or pass `--no-verify`, and pushes can't force-push. `run_command` refuses a
deny-list of destructive patterns and enforces the command timeout.

The deny-list only catches accidents — it is **not** a sandbox. An approved
command runs with your full permissions, so read it before you press `y`.
File tools, by contrast, are jailed to the project directory, symlinks
included. See the README's
[approval-gate notes](../README.md#what-the-approval-gate-does-and-doesnt-protect).

## Plan mode

`/plan` (or `ctrl+l`) turns on plan mode: the agent must lay out its work
as a `todo_write` checklist before mutating anything, and the checklist is
mirrored to `~/.prettylama/saves/plan-<timestamp>.md` — written on the
first planning call and rewritten in place as steps complete, so the file
always reflects the live state (front matter carries the model and
`progress: done/total`). `/plan save` rewrites the file manually; `/plan
off` stops mirroring.

## MCP servers

PrettyLama speaks the [Model Context Protocol](https://modelcontextprotocol.io)
as a client over stdio, so the agent can use tools from MCP servers
(filesystem, databases, browsers, internal APIs, …). Configure them in
`~/.prettylama/config.json`:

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

`command` is required; `args`, `env` and `dir` are optional. Reload with
`/mcp reload` (a restart works too).

How it behaves:

- Servers connect lazily: when agent mode turns on, at launch if agent mode
  was restored, or with `/mcp reload`. Chatting without agent mode spawns
  nothing.
- Each tool is exposed as `mcp_<server>_<tool>` (sanitized to Ollama's
  tool-name alphabet, capped at 64 chars, `_2`-style suffix on collisions).
  The MCP `inputSchema` is passed through as the tool's parameters.
- Every MCP tool call **asks for approval** — the client cannot know whether
  a remote tool mutates anything. The card shows the server, tool and
  pretty-printed arguments; `y` / `a` / `A` / `n` / `esc` behave like built-in
  tools.
- `/mcp` lists configured servers and their state, `/mcp tools` lists the
  model-facing names, `/mcp reload` reconnects. Failed connections report the
  reason in the transcript.
- Calls time out after 60 s and output is truncated like other tool results.
  Servers stay running until you quit or reload.

Only stdio servers are supported (not HTTP/SSE); server-initiated `ping` and
`roots/list` are answered, other client capabilities (sampling) are refused.

## Skills

Skills are instruction packages: markdown files in
`~/.prettylama/skills` (global) or `.prettylama/skills` under the project
(project wins on name clashes). The filename stem is the skill name.

- `/skills` lists the discovered skills
- `/skill <name>` loads a skill's instructions into the session

## Voice mode

`ctrl+v` (or `/voice`) switches to push-to-talk, Gemini-Live style:

1. **hold `space` and talk**; release to send (release is detected from the
   key-repeat stream)
2. ffmpeg captures the mic as 16 kHz audio; whisper.cpp transcribes it
   **locally** — nothing leaves your machine
3. the transcript becomes a normal message and the reply streams as usual
4. finished sentences are **spoken aloud** (macOS `say`, Linux
   `espeak-ng`/`espeak`/`flite`, Windows SAPI) as they arrive;
   code blocks and thinking stay silent
5. when the llama finishes, it listens again automatically

Holding `space` while it speaks barges in (stops speech and generation);
`esc` stops without re-listening; `ctrl+v` leaves voice mode. Recordings
are capped at 2 minutes.

Tuning (all persist):

- `/voice voice <name>` — pick a TTS voice (`say -v ?` on macOS,
  `espeak-ng --voices` on Linux list them)
- `/voice rate <wpm>` — speech rate (default ~175)
- `/voice model <path>` — swap whisper models; `reset` returns to the
  default English *small* model (~190 MB, auto-downloaded to
  `~/.prettylama/voice/`)

Transcription quality: the default small model, a Silero voice-activity
detector (drops background noise), and feeding your last message as a
whisper prompt all help out of the box. Larger models (`medium.en`,
`turbo`) improve accuracy on accents; `turbo` is multilingual (language
auto-detected) — use it for non-English input.

## Configuration & data

Everything lives in `~/.prettylama/`:

| Path | Contents |
| --- | --- |
| `config.json` | theme, last model, system prompt, search count, voice settings, agent settings, context (`num_ctx`, `keep_alive`), sampling params, auto-compact toggle, `history_limit` (saved-session cap, default 20), `api_key` (the `/apikey` web-search key) |
| `history.json` | saved sessions (most recent `history_limit` unpinned ones; pinned sessions always kept), each with a title, pin flag and full message list |
| `voice/` | auto-downloaded whisper models |
| `saves/` | exported responses, `/export` transcripts and plan-mode mirrors |
| `paste/` | clipboard images attached with `/paste`, re-read by restored sessions |
| `skills/` | global skills (`.prettylama/skills` under the project for project ones) |

Writes are atomic (temp file + rename), so an interrupted write won't
corrupt your data.

## Environment variables

| Variable | Purpose |
| --- | --- |
| `OLLAMA_HOST` | Ollama server (`host:port` or full URL) |
| `PRETTYLAMA_BASE_URL` | explicit server URL (overrides `OLLAMA_HOST`) |
| `OLLAMA_API_KEY` | web-search key — or save it with `/apikey` (env wins when both are set) |
| `PRETTYLAMA_SEARCH_RESULTS` | default search result count (1–10) |
| `PRETTYLAMA_VOICE_INPUT` | ffmpeg mic input override (e.g. `:1` on macOS) |

## Slash command reference

| Command | Description |
| --- | --- |
| `/model [name]` | switch model (no arg opens the picker) |
| `/theme [name]` | switch theme (no arg cycles) |
| `/system [msg]` | set/clear the system prompt |
| `/search [-n N] [-s] query` | web search; `-s` summarizes |
| `/pull <model>` | download a model with progress; `esc` cancels |
| `/delete <model>` | delete a local model (confirms with `y`) |
| `/show [model]` | model details |
| `/ps` | models loaded in memory (RAM/VRAM, keep-alive expiry) |
| `/version` | PrettyLama build version and the connected server's version |
| `/usage [reset]` | session token totals |
| `/temp · /top-p · /top-k · /seed · /num-predict · /repeat-penalty` | sampling controls; `reset` restores defaults |
| `/ctx [n]` · `/ctx keep <min\|0\|-1>` | context window · keep-alive |
| `/compact [n·status·--on·--off]` | preview, then summarize the transcript |
| `/file [path]` | attach text/PDF/docx/image (no path = file browser) |
| `/detach [n·name·all]` | remove pending attachments |
| `/remote [host]` | switch Ollama server (`reset` = localhost) |
| `/apikey [key·clear]` | save/clear the web-search key (config.json, never displayed) |
| `/sessions` · `/history` | browse saved sessions — `/` fuzzy-search, `p` pin, `d` delete |
| `/save [title]` | save current session (title derives from the first message) |
| `/export [name]` | save the whole chat to `~/.prettylama/saves/<name>.md` |
| `/paste` | attach the clipboard image (also `alt+ctrl+v`) |
| `/copy` | copy last reply |
| `/edit` | edit the last message |
| `/select` | toggle mouse text selection |
| `/think` · `/nothink` | toggle the model's reasoning phase |
| `/agent [on·off]` · `undo` · `rounds` · `timeout` · `policy` | coding-agent controls |
| `/mcp [reload·tools]` | MCP servers: status, reconnect, tool names |
| `/plan [on·off·save]` | plan mode with `.md` mirror |
| `/skill · /skills` | load / list skills |
| `/voice [opts]` | push-to-talk voice mode and tuning |
| `/clear` · `/new` | start a new chat |
| `/models` | open the model picker |
| `/help` | toggle help |
| `/quit` · `/exit` | quit |

## Key binding reference

| Key | Action |
| --- | --- |
| `enter` | send / run command (queues a follow-up while streaming) |
| `shift+enter` | new line in composer |
| `esc` | stop generation / cancel / go back |
| `ctrl+v` | toggle voice mode |
| `space` | hold-to-talk · barge in (voice mode) |
| `ctrl+r` | regenerate last reply |
| `ctrl+y` | copy last reply |
| `ctrl+e` | edit last message |
| `ctrl+g` | toggle mouse text selection |
| `ctrl+↑` / `ctrl+↓` | prompt history |
| `ctrl+f` | search the transcript (jump to match) |
| `@` | fuzzy attach from cwd subtree |
| `ctrl+x` | remove last pending attachment |
| `alt+ctrl+v` | paste clipboard image as attachment |
| `ctrl+n` | new chat |
| `ctrl+j` | model picker |
| `ctrl+s` | save session |
| `ctrl+t` | cycle theme |
| `ctrl+u` | clear input |
| `tab` | autocomplete `/` |
| `ctrl+p` | command palette |
| `ctrl+a` | toggle agent mode |
| `ctrl+l` | toggle plan mode |
| `↑↓ pgup pgdn wheel` | scroll chat · scroll open overlays |
| `y/n/a/A/esc` | agent approvals |
| `click on save .md` | export response |
| `ctrl+h` | toggle help |
| `ctrl+c` | quit |

## Troubleshooting

- **"failed to connect to ollama"** — is Ollama running? The error screen
  accepts a new host directly; `/remote <host>` works from the picker too.
- **No models in the picker** — run `ollama pull <model>` from a shell, or
  use `/pull <model>` inside PrettyLama.
- **Search fails with "unauthorized"** — check your API key
  (`OLLAMA_API_KEY` or `/apikey status`) at ollama.com/settings/keys.
- **Images don't render / vision questions fail** — switch to a
  vision-capable model (`llama3.2-vision`, `qwen2.5-vl`, `gemma3`, …).
- **Voice transcription is poor** — try `/voice model turbo` for
  multilingual or `medium.en` for accents.
- **Context gauge is red** — either `/compact` (it previews first) or
  `/ctx <bigger n>` for a larger window.