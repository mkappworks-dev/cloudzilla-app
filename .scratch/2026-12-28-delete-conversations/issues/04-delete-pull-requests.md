# 04: Delete a pull request

Created: 2026-12-28
Category: enhancement
Status: ready-for-agent
Blocked by: 03

Spec: [../spec.md](../spec.md)

## What to build

- Leaving the Stack, cancelling and deleting Runs with logs, artifacts and caches, `refs/pull/<n>/head`.
- `strict_commits_since` and the names and secret locations of blocked commits.
- The warnings for merged and stacked ones.

## Files

- `internal/service/deletion_service.go`, `stack_restack.go`, `workflow_run_service.go`, `internal/store/invite_list_store.go`, `symbol_store.go`, `secret_alert_store.go`

## Acceptance criteria

- [ ] Bottom, middle and top of a Stack
- [ ] A Run in progress is cancelled, and its runner stops
- [ ] A commit only the pull request held no longer opens by its address; one on a branch does
