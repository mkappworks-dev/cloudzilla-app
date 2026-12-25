# 05: cz workflow run

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 03

Spec: [../spec.md](../spec.md) (`cz workflow run`)

## What to build

- The command and its client method, with the per-input messages of a `422`.

## Files

- `cmd/cz/workflow.go`, `internal/cli/runs.go`, `docs/cli.md`

## Acceptance criteria

- [ ] Boolean, number, choice, environment and string inputs start a Run with the typed value
- [ ] `-f version=007` arrives as `007`
- [ ] Every bad input is named, and a SHA or `refs/…` prints the server's reason
