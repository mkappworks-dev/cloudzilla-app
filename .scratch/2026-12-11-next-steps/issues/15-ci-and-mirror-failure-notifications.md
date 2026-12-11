# 15: Notify on failed CI Runs and failing mirrors

Created: 2026-12-11
Category: enhancement
Status: done

Spec: [spec.md](../spec.md) (Stream 3: tell the right people)

Type: gap · Effort: S-M · Evidence: verified in code

## Evidence

- No Run type in `internal/model/notification.go`; `WorkflowRunService.notifyCompleted` (`workflow_run_service.go:56`) feeds only webhooks and checks; CI spec, Out of scope: "Notifications for failed Runs"
- `docs/repo-mirrors.md:63`: a failed sync "stores the message and backs off", shown only in repo settings; mirrors spec, Out of scope: notifying on failure and an admin list of mirrors

## User impact

A push that breaks main, or a mirror whose token expired, goes unnoticed for days.

## What to build

- [x] The pusher (and watchers who opt in) get a notification when a Run they triggered fails
- [x] Repo admins get one notification when a mirror moves from healthy to failing
- [x] Optional: `/admin/mirrors` listing every mirror with its last error (may split out)

## Comments

Claude (2026-12-11): `run_failed` goes to the Run's trigger user and to watchers with the new "Failed runs in watched
repositories" setting (`users.notify_run_failures`, off by default); cancelled Runs send nothing. `mirror_failed` fires
when `RecordFailure` returns a failure count of 1.

Claude (2026-12-12): `/admin/mirrors` added after all: every mirror with Failing (and the streak length), Syncing (lease
held), Not synced yet or Healthy, last and next sync, and the last error, the longest failure streak first. A tab on
every admin page; a warning when `mirror.enabled` is off. No pagination: an instance has few mirrors.
