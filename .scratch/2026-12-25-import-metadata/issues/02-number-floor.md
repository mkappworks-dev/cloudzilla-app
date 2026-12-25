# 02: New numbers start above the source's

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: —

Spec: [../spec.md](../spec.md) (Numbers)

## What to build

- `repositories.number_floor`, default 0, used by `IssueStore.Create` and `PullStore.Create`.
- `createFromImport` sets it in the insert, so the repository is never visible without it.

## Files

- `internal/store/issue_store.go`, `internal/store/pull_store.go`, `internal/store/repo_store.go`
- `internal/service/repo_import.go`
- `internal/db/migrations/`

## Acceptance criteria

- [ ] With a floor of 57 the first issue is 58 and the first pull request is 58
- [ ] With a floor of 0 numbering is unchanged
- [ ] A fork or a template copy of the repository starts from 0
