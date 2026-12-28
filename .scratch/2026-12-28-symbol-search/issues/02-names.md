# 02: Store and match names

Created: 2026-12-28
Category: enhancement
Status: ready-for-agent
Blocked by: 01, and the merge of `fix/code-navigation-memory`

Spec: [../spec.md](../spec.md)

## What to build

- Migration 220 (check the number again) and the names column; `symbols.Pack` fills it; `symbols.Version` goes up.
- Matching and order in `internal/symbols`, and the store's query. Compare matching in Postgres with matching in Go on
  50,000 Linux files and keep the numbers here.

## Acceptance criteria

- [ ] The table test covers every rule under What matches
- [ ] No text a person types acts as a pattern
- [ ] Names are gone after `Forget`, the cleanup and the removal of the row
- [ ] Size, time and memory are recorded here
