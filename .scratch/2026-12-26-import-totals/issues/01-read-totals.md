# 01: Read the totals

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent

Spec: [../spec.md](../spec.md) (Where a total comes from; Rules)

## What to build

- Migration (207, check again): `imports.totals JSONB NOT NULL DEFAULT '{}'`, kind to count. Model and store, written together with `number_floor`.
- `sourceInfo.totals`, filled by `check` of both sources.
- GitHub: one GraphQL query with `totalCount` for the ticked kinds.
- GitLab: `X-Total` with the list's own filters; `tags_count=true` summed over the registry repositories.

## Files

- `internal/service/import_github.go`, `import_gitlab.go`, `import_gitlab_packages.go`, `import_api.go`, `import_records.go`, `internal/store/import_store.go`, `internal/model/import.go`, `internal/db/migrations/`

## Acceptance criteria

- [ ] An import from each source stores the totals of its ticked kinds and of no other
- [ ] A refused, failing or nonsensical count leaves that kind without a total and the import finishes
- [ ] A missing `X-Total` leaves no total rather than zero
- [ ] A retry replaces the totals
- [ ] The token goes only to the hosts it goes to today
- [ ] By hand on a throwaway server: totals of a real public GitLab project match what arrives
