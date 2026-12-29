## What does this change?

<!-- A short description, and the issue it closes if any: "Closes #123". -->

## How was it tested?

<!-- Tests added or updated, and anything you checked by hand. -->

## Checklist

- [ ] `gofmt -l .` prints nothing, and `go vet ./...` and `go test -race ./...` pass
- [ ] Tests cover the change
- [ ] README / user guide updated if a command, key or setting changed
- [ ] Changes to agent safety checks (path jail, approval gate, git ref validation) were fuzzed
- [ ] `CHANGELOG.md` updated under **Unreleased** for user-visible changes
