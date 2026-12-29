# Contributing to PrettyLama

Thanks for your interest in improving PrettyLama! Bug reports, feature ideas,
docs fixes and pull requests are all welcome.

## Reporting bugs and requesting features

Open an [issue](https://github.com/CuriouzK0d3r/PrettyLama/issues) and include:

- what you did, what you expected, and what happened instead
- your OS and terminal emulator, the output of `/version`, and the Ollama
  version (`ollama --version`)
- the model you were using, if relevant

Security problems should **not** go in a public issue — see
[SECURITY.md](SECURITY.md).

## Development setup

You need Go (the version in `go.mod`) and a running
[Ollama](https://ollama.com/download) server to try changes by hand.

```sh
git clone https://github.com/CuriouzK0d3r/PrettyLama.git
cd PrettyLama
go run ./cmd/prettylama
```

[docs/architecture.md](docs/architecture.md) explains how the app is put
together and walks through common extensions (new slash commands, agent
tools, request options).

## Before you open a pull request

CI runs these on Linux, macOS and Windows; please run them locally first:

```sh
gofmt -l .            # must print nothing
go vet ./...
go test -race ./...
```

Guidelines:

- Keep pull requests focused — one fix or feature per PR.
- Changes to the agent's safety checks (`resolveAgentPath`, `isGitRefSafe`,
  the approval gate) need tests. Run the matching fuzz target for a minute:
  `go test ./ui -run '^$' -fuzz '^FuzzResolveAgentPath$' -fuzztime 1m`.
- Add or update tests for behavior changes. The `ui` package tests drive the
  `App` directly, without a TTY; see the Testing section of the
  architecture doc.
- Update the [README](README.md) and [user guide](docs/user-guide.md) when you
  add or change a command, key binding or setting.
- Write commit messages in the imperative mood (`fix: ...`, `feat: ...`).

By contributing, you agree that your contributions are licensed under the
project's [MIT License](LICENSE).
