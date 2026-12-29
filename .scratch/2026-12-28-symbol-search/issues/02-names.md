# 02: Store and match names

Created: 2026-12-28
Category: enhancement
Status: done
Blocked by: 01, and the merge of `fix/code-navigation-memory`

Spec: [../spec.md](../spec.md)

## What to build

- Migration 220 (check the number again) and the names column; `symbols.Pack` fills it; `symbols.Version` goes up.
- Matching and order in `internal/symbols`, and the store's query. Compare matching in Postgres with matching in Go on
  50,000 Linux files and keep the numbers here.

From `fix/code-navigation-memory`, to check again once it has merged:

- `symbols.Version` becomes 2 there, so it becomes 3 here.
- One budget of two parses for the whole server. `analyse` takes from it, so never call `analyse` or `Parse` while
  holding a slot.
- Builds batch by `Packed.Size()`. The names column counts in that size.

## Acceptance criteria

- [x] The table test covers every rule under What matches
- [x] No text a person types acts as a pattern
- [x] Names are gone after `Forget`, the cleanup and the removal of the row
- [x] Size, time and memory are recorded here

## Measured

On 2026-12-29, PostgreSQL 18 in Docker, all 66,308 supported files of Linux (more than the 50,000 a repository may have)
and the 13,620 of Kubernetes.

| What                                       | Linux         | Kubernetes  |
| ------------------------------------------ | ------------- | ----------- |
| Names, uncompressed and as stored          | 91 and 36 MB  | 3 MB        |
| `symbol_files` before and after            | 494 and 538 MB | not run    |
| Search, matching in Go                     | 430 to 640 ms | 35 to 42 ms |
| Only finding the files, in Postgres        | 110 to 120 ms | 16 to 19 ms |

Matching in Go was chosen. One code path covers every rule, no typed text gets into a query, and the names are stored once.
In Postgres, two common letters still send 60 MB of names to the server, starts of words need every row, and ignoring case
needs a second, lower-case copy. Storing the names uncompressed wasn't faster.

A search adds up to 77 MB of short-lived memory on Linux and 5 MB on Kubernetes, and keeps at most 4,096 names.
