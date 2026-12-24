# 10: `cache:` in the Workflow file

Created: 2026-12-24
Category: enhancement
Status: ready-for-agent
Blocked by: 05, 07

Spec: [../spec.md](../spec.md) (Dependency cache)

## What to build

- Parse `cache` with `key`, `path` and `restore-keys`; `hashFiles` allowed there and nowhere else.
- Store on the Job (migration), send in `JobSpec`. The runner hashes the checkout before it deletes it, restores before
  the first Step, and saves after a passing Job.
- Log lines for hit, prefix hit, miss, saved, too large, and "fork Runs don't use the cache".
- `docs/ci.md`: Cache section, scopes, limits, a warning against caching secrets, and that `cache:` is an extension.

## Files

- `internal/ci/workflow/`, `internal/db/migrations/`, `internal/store/workflow_run_store.go`
- `internal/service/workflow_run_create.go`, `ci_runner_service.go`, `internal/ci/runner/job.go`, `docs/ci.md`

## Acceptance criteria

- [ ] Parser tests for each form, the entry limit, a glob path, and `hashFiles` outside `cache`
- [ ] Runner against a test server: miss, save, exact hit, prefix hit, no save after a failure
- [ ] An approved fork Run logs a miss and leaves `ci_caches` unchanged
- [ ] A storage failure leaves the Job green with a log line
- [ ] A scheduled Run saves to and restores from the default branch, once stream 01 has the event
- [ ] Docs updated
- [x] `PathMatcher` uses stream 01's file-path patterns (`compilePatterns(patterns, true)`) in place of its own rewrite
