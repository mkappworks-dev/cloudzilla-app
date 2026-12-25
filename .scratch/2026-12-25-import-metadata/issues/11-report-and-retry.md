# 11: Problems, counts and retry

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 06, 07, 08, 09, 10

Spec: [../spec.md](../spec.md) (Retry and the report, Limits)

## What to build

- Counts per kind and the problem list from `import_items`.
- `import.max_records`, and Retry on the same job.

## Files

- `internal/service/import_service.go`, `internal/store/import_item_store.go`, `internal/config/`

## Acceptance criteria

- [ ] One bad record doesn't stop the others
- [ ] Retry fetches only what is missing, overwrites nothing edited here and brings back nothing deleted here
- [ ] Retry needs a token and seals it like the first one
- [ ] An endless source stops at the record limit and says so
- [ ] Metrics count finished, failed and cancelled imports
