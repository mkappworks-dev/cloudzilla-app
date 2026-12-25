# 03: cz run list, view, rerun and cancel

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 01, 02

Spec: [../spec.md](../spec.md) (Runs; decision 3)

## What to build

- The four commands and their client methods.
- The waiting lines in `list` and `view`, with the Run's URL.

## Files

- `cmd/cz/run.go`, `internal/cli/runs.go`, `docs/cli.md`

## Acceptance criteria

- [ ] `list` pages up to `--limit` and passes each filter on
- [ ] `view --log` pages a log of more than 5,000 lines to its end, and `--log-failed` skips the Jobs that passed
- [ ] A held Run names its reason and URL, and nothing offers to approve it
- [ ] A refusal prints the server's reason, and a missing scope names `repo:write`
