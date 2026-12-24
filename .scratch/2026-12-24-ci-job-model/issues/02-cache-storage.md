# 02: Cache storage, scopes and eviction

Created: 2026-12-24
Category: enhancement
Status: done
Blocked by: —

Spec: [../spec.md](../spec.md) (Dependency cache)

## What to build

- Migration `187_create_ci_caches.sql` (re-check the number): `repo_id` without a foreign key, `scope`, `key`, `version`,
  `size`, `sha256`, `storage_key`, `created_at`, `last_used_at`; unique on (`repo_id`, `scope`, `version`, `key`).
- `CICacheStore` and `CICacheService`, wired into `Stores` and `Services`: restore, save, list, delete, expiry, purge.
- Scopes worked out from the Run on the server, per the spec's table. Fork Runs are refused in the service.
- Save spools to a temp file and enforces `ci.max_cache_bytes`. Eviction and insert share one transaction under a
  per-repository advisory lock. The first save of a key wins.
- `POST /api/runner/jobs/{id}/cache/restore` and `/cache`, authenticated with the `czj_` token. Request types go in a
  new file, `internal/ci/runnerapi/cache.go`.
- `ci.max_cache_bytes`, `ci.max_cache_bytes_per_repo` and `ci.cache_retention`, listed on `/admin/runners` if the
  other storage limits are.
- Expiry and orphans join the hourly sweep; repository purge, user and organization deletion clean up as for artifacts.

## Files

- `internal/db/migrations/`, `internal/store/ci_cache_store.go`, `internal/service/ci_cache_service.go` (new)
- `internal/handler/ci_runner_cache_handler.go` (new), `internal/router/router.go`, `internal/config/config.go`
- `internal/service/repo_service_lifecycle.go`, `user_service.go`, `org_service.go`, `cmd/server/main.go`
- `docs/storage.md`, `docs/configuration.md`

## Acceptance criteria

- [x] A fork Run can neither restore nor save: waiting, approved and re-run
- [x] A branch reads its own and the default branch's caches, not a sibling's; a pull request also reads its base's
- [x] Exact key first, then restore keys newest first; another version hash is a miss
- [x] The least recently used go first at the cap; two parallel saves do not pass it
- [x] Oversized answers `413`; `0` turns caching off; a second save of a key changes nothing
- [x] Expiry and purge delete rows and objects
- [x] `docs/storage.md` and `docs/configuration.md` updated

## Notes

- `workflow_runs_event_check` has no `schedule` event until stream 01 merges, so its scope is untested. A Run saves to its
  own ref. Ticket 10 checks that a scheduled Run's ref is the default branch and adds the case.
- `/admin/runners` lists no storage limits, so the new keys are only in `docs/configuration.md`.
- The sweep, purge and deletion hooks go through `WorkflowLogService.WithCaches`, so `main.go` and the three delete paths
  are unchanged.
