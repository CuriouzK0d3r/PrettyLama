# Security Policy

## Supported versions

PrettyLama is pre-1.0. Security fixes land on `main` and in the latest
release only.

## Reporting a vulnerability

Please **do not** open a public issue for security problems.

Report them privately through GitHub's
[private vulnerability reporting](https://github.com/CuriouzK0d3r/PrettyLama/security/advisories/new)
("Report a vulnerability" on the repository's **Security** tab). Include a
description of the issue, steps to reproduce, and the impact you expect.

You should get an acknowledgement within a week. Once a fix is ready, it will
be released and the advisory published, with credit to you unless you prefer
otherwise.

## Scope notes

Agent mode lets a model read files and, after your approval, write files and
run commands in the directory PrettyLama was launched from. MCP servers run
as local processes with your user's permissions.

**In scope, and especially appreciated:**

- a mutating tool that runs without passing the approval gate
- a file tool reading or writing outside the project directory (the path
  jail), by any route: symlinks, `..`, encodings, races
- an approval card that misrepresents what the call will do
- a git tool argument that can inject a flag or a second argument
- `fetch_url` reaching internal or private addresses

**Known limitation, not a vulnerability:** `run_command` is not sandboxed.
Once you approve a command it runs with your permissions, and its small
deny-list is an accident guard that is easy to get around on purpose. A
report that a crafted command avoids the deny-list is a hardening
suggestion, which is welcome as a regular issue.
