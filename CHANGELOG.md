# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project uses
[Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.1.0]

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

### Changed

- Environment variables now use the `PRETTYLAMA_` prefix. The earlier
  `PRETTYLLAMA_` spelling is still read as a fallback.

[Unreleased]: https://github.com/CuriouzK0d3r/PrettyLama/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/CuriouzK0d3r/PrettyLama/releases/tag/v0.1.0
