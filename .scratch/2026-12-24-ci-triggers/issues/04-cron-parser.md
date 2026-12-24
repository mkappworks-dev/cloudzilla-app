# on.schedule: cron parsing and NextAfter

Created: 2026-12-24
Category: enhancement
Status: done

Spec: [CI triggers](../spec.md).

## Scope

- Parse `on.schedule` as a list of `{cron: "..."}` into `Triggers.Schedule`.
- Five POSIX fields in UTC: `*`, lists, ranges, steps, month and weekday names; day-of-month and day-of-week match
  when either matches if both are set. No macros, no seconds. Errors carry the entry's line.
- A pure `NextAfter(t time.Time) time.Time` in `internal/ci/workflow`.
- `Triggers.Matches` never matches a `schedule` event from push or pull request paths.

## Files

- `internal/ci/workflow/` (a new `cron.go` and tests), `workflow.go`

## Acceptance criteria

- [x] Table tests for each field form and each error
- [x] `NextAfter` tests across month ends, leap days, Sunday as 0 and 7, and the either-matches rule
