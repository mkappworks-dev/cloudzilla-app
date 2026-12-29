# 03: Delete an issue or a discussion

Created: 2026-12-28
Category: enhancement
Status: done
Blocked by: 01, 02

Spec: [../spec.md](../spec.md)

## What to build

- `DeletionService`: checks, the purge, `cleanup` and its sweep, audit entries, the `deleted` webhook action (none for a private issue;
  built last, once `fix/private-issue-webhooks` is on `main`).
- The dialog and its route, with the typed number and "Confirm it's you".
- Late feed entries, notifications and deliveries are refused.

## Files

- `internal/service/deletion_service.go`, `internal/store/`, `internal/handler/`, `internal/view/components/`, `cmd/server/main.go`

## Acceptance criteria

- [x] Every row of the table in the spec that applies to them
- [x] Images go unless other text names them
- [x] A test fails for a foreign key or copy the purge does not know
- [x] Personal access tokens and the Workflow token are refused
