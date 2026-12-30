# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project uses
[Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.1.0] - 2026-12-30

First public release.

### Added

- Streaming chat with Ollama, with markdown rendering, syntax-highlighted
  code blocks and a live reasoning display for thinking models
- Model picker (local and cloud models) and model management: `/pull`,
  `/delete`, `/show`, `/ps`
- Agent mode, with read-only and approval-gated tools, a diff preview, undo,
  plan mode and a todo checklist
- MCP server support (stdio)
- Web search via the Ollama API, with optional summarization
- File attachments: text, code, PDF, DOCX and images, with inline terminal
  image rendering
- Push-to-talk voice mode, with local whisper.cpp transcription and
  platform text-to-speech
- Persistent sessions, exports, themes, skills and sampling controls
- The animated llama mascot
- Command-line flags: `--model`, `--host`, `--version` and `--help`
- One-shot mode: `-p "<prompt>"`, or piped or redirected input, answers
  once on stdout without opening the TUI, e.g.
  `git diff | prettylama -p "write a commit message"`
- Prebuilt release archives for macOS, Linux and Windows (amd64 and arm64)
- Fuzz tests for the agent's path jail, git ref validation and fuzzy edit
  matching, run in CI

### Changed

- Environment variables use the `PRETTYLAMA_` prefix. The earlier
  `PRETTYLLAMA_` spelling is still read as a fallback.
- **Auto-approve (`A`) takes two presses and lasts only for the current
  session.** Previously one `A` saved the `always` policy to config.json, so
  it silently applied to every later session in any project. A
  `⚠ auto-approve` chip shows in the mode bar whenever prompts are off.
- The docs state clearly that `run_command` is not sandboxed.

### Fixed

- **Security:** the agent's path jail could be escaped through a symlink
  that points outside the project, when the rest of the path didn't exist
  yet (`outlink/new/dir/file`): `write_file` created the missing
  directories and wrote outside the project. Broken (dangling) symlinks are
  now refused too.
- `run_command`'s timeout didn't stop commands that the shell runs as a
  child process (every command under dash, Ubuntu's `sh`, and multi-command
  lines everywhere). The whole process tree is now killed on timeout.
- Sessions saved within the same second got the same ID, so pinning or
  deleting one could affect another. IDs are now unique.

[Unreleased]: https://github.com/CuriouzK0d3r/PrettyLama/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/CuriouzK0d3r/PrettyLama/releases/tag/v0.1.0
