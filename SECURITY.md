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
as local processes with your user's permissions. Issues where the approval
gate can be bypassed, or where a tool reaches outside what it promises, are
in scope and especially appreciated.
