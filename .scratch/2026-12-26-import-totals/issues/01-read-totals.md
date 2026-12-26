# 01: Read the totals

Created: 2026-12-26
Category: enhancement
Status: done

Spec: [../spec.md](../spec.md) (Where a total comes from; Rules)

## What to build

- Migration (207, check again): `imports.totals JSONB NOT NULL DEFAULT '{}'`, kind to count. Model and store, written together with `number_floor`.
- `sourceInfo.totals`, filled by `check` of both sources.
- GitHub: one GraphQL query with `totalCount` for the ticked kinds.
- GitLab: `X-Total` with the list's own filters; `tags_count=true` summed over the registry repositories.

## Files

- `internal/service/import_github.go`, `import_gitlab.go`, `import_gitlab_packages.go`, `import_api.go`, `import_records.go`, `internal/store/import_store.go`, `internal/model/import.go`, `internal/db/migrations/`

## Acceptance criteria

- [x] An import from each source stores the totals of its ticked kinds and of no other
- [x] A refused, failing or nonsensical count leaves that kind without a total and the import finishes
- [x] A missing `X-Total` leaves no total rather than zero
- [x] A retry replaces the totals
- [x] The token goes only to the hosts it goes to today
- [x] By hand: the totals read from a real public GitLab project match its lists. A full import needs an account token and is not tried, nor is a count from github.com
