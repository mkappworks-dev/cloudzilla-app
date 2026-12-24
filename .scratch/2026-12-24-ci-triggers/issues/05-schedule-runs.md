# Scheduled Runs: schedule table, sync and scheduler

Created: 2026-12-24
Category: enhancement
Status: done
Blocked by: 04

Spec: [CI triggers](../spec.md).

## Scope

- Migration `185_create_workflow_schedules.sql` (re-check the number): `repo_id`, `workflow_path`, `cron`,
  `next_run_at`, `claimed_until`, unique on (`repo_id`, `workflow_path`, `cron`).
- Sync: after a push that moves the default branch and after the default branch changes, replace the repository's rows
  from that branch's Workflow files in one transaction; a file that does not parse adds no rows. Confirm whether a pull
  mirror sync reaches `OnPush`; if not, call the same sync after a mirror sync moves the default branch.
- Scheduler on the mirror pattern: every 30 seconds claim due rows with `FOR UPDATE SKIP LOCKED` and a short lease, set
  `next_run_at = NextAfter(now)`, create the Run. A missed tick runs once. Skip a tick when the previous scheduled Run
  of that Workflow started less than 5 minutes ago. Off when `ci.enabled` is off.
- A scheduled Run: event `schedule`, the default branch's ref and tip, no trigger user. `eligible` skips archived,
  deleted and CI-off repositories; their rows stay.
- The Actions tab's trigger filter gains Schedule; its mock changes in the same commit.
- `docs/ci.md`: Schedule section; move `schedule` out of Not supported.

## Files

- `internal/db/migrations/`, `internal/store/` (new store, wired into `Stores`)
- `internal/service/workflow_run_*.go`, `cmd/server/main.go` (start and stop the loop)
- `internal/view/pages/actions.templ`, `mockups/`

## Acceptance criteria

- [x] Store test: two concurrent claims start one Run
- [x] Service test with a fake clock: a missed hour starts one Run; the 5-minute floor holds
- [x] Sync tests: a push to the default branch, a push to another branch (no change), a broken file, a default-branch
      change
- [x] Archived and CI-off repositories start nothing, and resume when CI is turned back on
- [x] Docs and mock updated
