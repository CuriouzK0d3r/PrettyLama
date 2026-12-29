# PrettyLama Architecture

PrettyLama is a terminal chat client for Ollama built with
[Bubble Tea](https://github.com/charmbracelet/bubbletea) (the Elm-style
`Model / Update / View` loop), [Lip Gloss](https://github.com/charmbracelet/lipgloss)
for styling, and [Bubbles](https://github.com/charmbracelet/bubbles) widgets.
This document describes the code layout, the core data flow, the agent
loop, storage, and how to extend the app.

For end-user documentation, see [user-guide.md](user-guide.md); for build
and test commands, see the README's Development section.

---

## Package layout

| Package | Responsibility |
| --- | --- |
| `cmd/prettylama/` | entry point — boots the Bubble Tea program |
| `internal/env/` | reads `PRETTYLAMA_*` environment variables (with the legacy `PRETTYLLAMA_*` fallback) |
| `version/` | the build version, stamped via `-ldflags "-X github.com/CuriouzK0d3r/PrettyLama/version.Version=…"` |
| `mcp/` | Model Context Protocol client over stdio: JSON-RPC framing, process lifecycle, initialize handshake, tools/list and tools/call |
| `ui/` | the entire TUI: app state machine, rendering, commands, agent tools, voice wiring (largest package) |
| `ollama/` | HTTP client for the Ollama API (`/api/chat` streaming, `/api/tags`, `/api/pull`, `/api/delete`, `/api/show`, web search) and shared types |
| `storage/` | persistence: `config.json`, `history.json`, saved sessions, exports, skill discovery |
| `voice/` | audio capture (ffmpeg), local transcription (whisper.cpp), speech synthesis (macOS `say`, Linux espeak-ng/espeak/flite, Windows SAPI), voice-activity detection |
| `mascot/` | the animated llama: poses, moods, and frames |

Notable files in `ui/`:

- `app.go` — the `App` struct (all UI state), the message types, `NewApp`
  / `Init`, config persistence, and the top-level `View` dispatch
- `update.go` — the `Update` loop: every Bubble Tea message is folded
  into `App` state here (keys, stream ticks, background results)
- `keys.go` — key and mouse handling per screen state (chat, model
  picker, file browser, sessions, connection-error) plus prompt history
- `commands.go` — slash-command dispatch (`SlashCommand`) and the
  per-command implementations with their argument parsing
- `stream.go` — the chat streaming lifecycle: sending, waiting for
  stream ticks, auto-resume after a dropped connection, usage
  accounting, stop and regenerate
- `sessions.go` — session persistence: save, list/filter, restore, delete
- `view_chat.go` — chat transcript rendering: message bubbles, tool results,
  streaming and search-progress messages
- `view_statusbar.go` — status, info and mode bars, the context gauge and
  token statistics
- `view_composer.go` — the prompt composer and input area
- `view_picker.go` / `view_sessions.go` / `view_files.go` / `view_pull.go` /
  `view_voice.go` / `view_welcome.go` — the other screens
- `compact.go` — context estimation, `/compact` (with confirmation
  preview), auto-compact trigger
- `model_mgmt.go` — `/pull`, `/delete`, `/show`, model-list refresh
- `markdown.go` / `highlight.go` — markdown rendering and chroma-based
  syntax highlighting
- `mention.go` — the `@` file-attach popup
- `agent.go` — the agent toolkit definition, tool dispatch, path jail,
  approval classification and agent system prompt
- `agent_tools_read.go` / `agent_tools_git.go` / `agent_tools_write.go` —
  tool implementations (read-only, git, and approval-gated writes)
- `approval.go` (approval prompt, diff preview and undo snapshots) /
  `agent_todo.go` / `plan_mode.go` — the rest of the coding-agent subsystem
- `skills.go` — skill discovery and activation
- `terminal_image.go` — half-block image rendering in the transcript
- `voice_mode.go` — voice UI state machine

## The App state machine

`App.state` is one of:

```
stateLoading → stateModelPicker → stateChatting ──┬─ stateSaving
                                                  ├─ stateSessions
                                                  ├─ stateFilePicker
                                                  ├─ stateToolApproval
                                                  ├─ statePulling
                                                  └─ stateError
```

Each state owns its key handling (`handleChatKeys`, `handleModelPickerKeys`,
`handlePullKeys`, …). The `Update` loop dispatches on the message type
first (window size, key, mouse, stream events, background results), then on
the state for keys.

## Streaming, the `Cmd` pattern

Bubble Tea drives the app with `Cmd`s that return messages. Chat streaming
works like this:

1. `sendMessage` appends the user turn and calls `startStream`, which
   starts a goroutine running `ollama.ChatStream(ctx, model, messages,
   noThink, tools, ch, opts...)` with a cancellable context.
2. `waitForStream` returns a `Cmd` that pops one event from the channel and
   turns it into a `streamTickMsg{content, thinking, toolCalls, done,
   stats, err}`.
3. `Update` writes content into `streamingRaw` (the in-flight bubble),
   accumulates tool-call fragments, and re-issues `waitForStream` — one
   event per tick.
4. On `done`, `finalizeStreamMessage` appends the assistant message,
   accumulates usage (`/usage`), and clears streaming state.

`esc` cancels via `streamCancel`; cancellation surfaces as
`ErrStreamCanceled` and the partial reply is kept if non-empty.

Dropped connections are retried automatically: `ChatStream` reports
`ErrStreamIncomplete` when the body ends before Ollama's final `done`
chunk, and the UI re-sends the turn with the partial text appended as the
assistant tail so the model continues (`resumeStream`, up to
`maxStreamRetries` attempts; never for compact/summarize streams or after
an esc stop).

While a reply streams, the composer stays live: typing flows into the
draft and `enter` queues a follow-up (`App.queue`). Each completed reply
flushes the queue's head automatically via `flushQueue` → `sendText` (the
same path `sendMessage` uses), except right after a user-requested stop.

The same channel pattern powers model pulls: `ollama.PullModel` emits
NDJSON lines as `PullEvent`s; the UI merges per-layer progress into one
overall bar and cancels via the context on `esc`.

Options: every request is shaped by `streamOptions()`, which translates
persisted settings (`num_ctx`, `keep_alive`, `temperature`, `top_p`,
`top_k`, `seed`, `num_predict`, `repeat_penalty`) into `ollama.Option`s
that mutate the `ChatRequest`.

## Context management

`estimateTokens()` is a cheap `char/4` estimate of the full payload
(including search blocks and attachment text). The status bar's context
gauge renders it against `autoCompactTokenThreshold` (24k).

`/compact` uses `compactableSpan(keepTurns)` to find the replaceable range
(message indices before the last `keepTurns` user turns), shows a preview
card with the range and token estimate, and waits for `y` before starting
a summarization stream. `finishCompact` swaps the span for a single
`[compact context]` assistant message. Auto-compact runs the same path
before sending when the estimate crosses the threshold — and, because it
runs mid-send, the original message's reply starts as soon as the summary
lands (`resumeAfterCompact` → a fresh `startStream` on the compacted
history).

## The agent loop

Agent mode wires the model's tool-calling into a closed loop:

1. The stream ends with `ToolCalls`; `finalizeAgentTurn` records the
   assistant turn and dispatches:
   - **mutating tools** needing approval (`toolNeedsApproval`: the policy,
     the per-session allow-list from `a`, and `sessionAutoApprove` from a
     confirmed `A A`, which is never persisted) → `approvalQueue` →
     `stateToolApproval` (diff preview, `y/a/A/n/esc`)
   - **mutating tools** auto-approved → synchronous run with an undo
     snapshot (`takeUndoSnapshot` snapshots affected files)
   - **read-only tools** → run as `Cmd`s; results return via `toolDoneMsg`
     and are stashed until the head of `pendingReadOnly` completes, so the
     API history preserves call order
2. Every tool gets a `tool`-role message appended to the transcript, and
   the run loops back to `startStream` until the model replies without
   tool calls or hits the round cap.
3. Every path a tool touches goes through `resolveAgentPath`, the path
   jail: it resolves symlinks along the longest existing prefix
   (`resolveExistingPrefix`, so missing directories behind an outward link
   are caught), refuses broken or looping links, and rejects anything
   outside the working directory. `FuzzResolveAgentPath` checks that
   invariant; CI fuzzes it on every push.
4. `run_command` runs with a 30 s timeout (raised via `/agent timeout`,
   up to 1 h), truncated output, and a deny-list of destructive patterns,
   an accident guard rather than a security boundary: commands are not
   sandboxed. Git tools validate every argument
   against a strict character class; `git_commit` never stages or
   bypasses hooks.

Plan mode (`/plan`) instructs the model to emit a `todo_write` checklist
first and mirrors it to `~/.prettylama/saves/plan-*.md`, rewritten in
place as steps complete.

Undo: `undoStack` holds `fileSnapshot`s (path, old bytes, existed flag);
`/agent undo [all]` replays them in reverse.

MCP tools (`ui/mcp.go` + `mcp/`): servers configured under `mcp_servers`
are spawned over stdio, handed the initialize handshake, and their
`tools/list` catalogs join `agentTools` as `mcp_<server>_<tool>` entries
(`agentToolset`). Every MCP call passes the approval gate (`isMutatingTool`)
and is routed by `runTool` to `runMCPTool`; results are flattened to text
for the transcript and the model. Connections are lazy and closed on quit
or `/mcp reload`.

## Storage

`storage` writes atomically (temp file + rename):

- `config.json` — preferences incl. context and sampling params, plus the
  `/apikey` web-search key (written owner-only, 0600)
- `history.json` — saved sessions with a derived-or-explicit title and a
  pin flag; the most recent `history_limit` (config, default 20) unpinned
  sessions are kept, pinned ones always survive the trim. Messages are
  stored self-contained (text attachments inline, images as metadata
  only — re-read from disk)
- `saves/` — exported responses, `/export` transcripts and plan mirrors
- `paste/` — clipboard images captured by `/paste`, re-read by restored
  sessions
- skills are discovered from `~/.prettylama/skills` and
  `.prettylama/skills` under the working directory (project wins)

## Rendering notes

- `renderChat` computes chrome height (`statusBar` + `inputArea`) and only
  resizes/goto-bottom the viewport when it changes.
- Assistant bubbles get a clickable `save as .md` chip; click hits are
  mapped via `saveButtons` (line + column ranges) against the mouse
  message.
- The composer is a `textarea.Model` (multiline) with `enter` remapped to
  send and `shift+enter` to newline; the `@`-mention popup tracks cursor
  position with `cursorPos()` (Line + LineInfo), since textarea has no
  `Position()` method.
- Images render inline via half-block characters (truecolor, degrading to
  256-color), composited over the bubble background and cached per file.
- `ctrl+f` transcript search runs over the rendered content: `chatContent`
  mirrors the raw viewport text, matches are byte offsets into each
  line's ANSI-stripped text, and the selection rewrites the viewport
  content with reverse-video SGR markers injected at the match
  (`reverseVisibleRange` walks escape sequences without counting them,
  and re-emits the reverse attribute after mid-match style resets).
- Non-ASCII analysis is avoided for hit-testing: the save chip label stays
  ASCII so column math stays exact.
- The transcript search rewrites the viewport content only while a match
  is selected; `enter` keeps the highlighted version on screen and the
  next content refresh (setChatContent) restores the raw one.

## Testing

```sh
go build ./...        # build
go vet ./...          # static analysis
go test ./...         # tests
go test -race ./...   # with the race detector
```

- `ui` tests drive the `App` directly (no TTY): `newTestApp`, fake chat
  servers (`chatTestServer` streams canned NDJSON, `modelMgmtServer` stubs
  pull/delete/show/tags), and direct `Update`/`SlashCommand` calls.
  Streaming is drained with `waitForStream()()` loops.
- Screenshot tests render every screen to ASCII for visual review:
  `DUMP_SCREENS=1 DUMP_DIR=/tmp/prettylama-screens go test ./ui -run
  TestDumpScreens`.
- `ollama` tests hit httptest servers; `BaseURL` is swapped with cleanup.

## Extending PrettyLama

To add a slash command:

1. Add a case in `SlashCommand` (ui/app.go) and the name to
   `slashCommands` for tab completion.
2. Implement the handler — follow the `cmd*` conventions: clear the input,
   report via `addSystemMessage`, persist via `persistConfig` when needed.
3. For long-running work, use the `Cmd`/message pattern (a goroutine +
   channel + a `waitFor*` command), never blocking `Update`.
4. Add a help-panel row, README/user-guide rows, and a test.

To add a request option: add a typed `ollama.With*` option, an App field +
config key, a `cmdParam`-style command, `streamOptions` wiring, and a test
asserting it lands in the captured request's `options` map.