# 15: Notify on failed CI Runs and failing mirrors

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent

Spec: [spec.md](../spec.md) (Stream 3: tell the right people)

Type: gap · Effort: S-M · Evidence: verified in code

## Evidence

- No Run type in `internal/model/notification.go`; `WorkflowRunService.notifyCompleted` (`workflow_run_service.go:56`) feeds only webhooks and checks; CI spec, Out of scope: "Notifications for failed Runs"
- `docs/repo-mirrors.md:63`: a failed sync "stores the message and backs off", shown only in repo settings; mirrors spec, Out of scope: notifying on failure and an admin list of mirrors

## User impact

A push that breaks main, or a mirror whose token expired, goes unnoticed for days.

## What to build

- [ ] The pusher (and watchers who opt in) get a notification when a Run they triggered fails
- [ ] Repo admins get one notification when a mirror moves from healthy to failing
- [ ] Optional: `/admin/mirrors` listing every mirror with its last error (may split out)
