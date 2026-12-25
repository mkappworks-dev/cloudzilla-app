# 01: Import jobs in the database

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: —

Spec: [../spec.md](../spec.md) (The job, The token)

## What to build

- An `imports` table, and `ImportService` reading and writing it instead of its map. Plain imports and mirrors move too and look the same to users.
- Leases with renewal, a worker that picks up queued, due and abandoned jobs, and the slot and per-user limits.
- The token sealed for the job's life, or in memory without a key. A token type that prints as `[redacted]`.
- Cancel, `import.metadata_timeout`, the 7-day end of paused jobs, and clean-up of jobs without a repository.

## Files

- `internal/service/import_service.go`, `internal/store/` (new `import_store.go`), `internal/secretbox`
- `internal/config/`, `cmd/server/main.go` (`RemoveStaleTemp`, `JobCounts`)
- `internal/db/migrations/`

## Acceptance criteria

- [ ] Existing import and mirror tests pass with jobs in the database
- [ ] A server stopped during the clone starts it again and publishes one repository
- [ ] Two workers never run the same job
- [ ] The token column is `NULL` after `done`, `failed`, `paused` and `cancelled`, and the token is in no log
- [ ] Without `security.secret_key` a restart pauses the job
- [ ] Cancelling a running clone creates no repository and removes its directory
- [ ] A mirror's stored token is untouched by the job's clean-up
