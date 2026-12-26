# 04: cz run watch

Created: 2026-12-25
Category: enhancement
Status: done
Blocked by: 03

Spec: [../spec.md](../spec.md) (Runs; decisions 2 and 3)

## What to build

- Append-only progress, polling, exit codes, `--exit-on-wait`.

## Files

- `cmd/cz/run_watch.go`, `docs/cli.md`

## Acceptance criteria

- [x] A held Run says so once per reason, and carries on when it is released
- [x] A held Job is named while other Jobs still run
- [x] Exit code `0`, `1` and `2` as the spec says
- [x] A `429` and a dropped connection don't end the watch, and a re-run is followed
