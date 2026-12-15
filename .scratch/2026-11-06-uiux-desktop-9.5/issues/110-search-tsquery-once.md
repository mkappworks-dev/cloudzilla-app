# Search ranking parses the query twice for every matched row

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `tech/wave-9-query-cost` | `.worktrees/tech+wave-9-query-cost` | — | polish (wave 9 review follow-ups) | S | — |

## Problem

`searchTSQuery` (`internal/store/search_store.go:26-30`) expands to
`CASE WHEN numnode(to_tsquery('english', $1)) = 0 THEN to_tsquery('simple', $1) ELSE to_tsquery('english', $1) END`.
It appears in the `WHERE` and again in every `ts_rank(…)` in `ORDER BY` (lines 97, 126 and 156). With a generic plan
it may be re-evaluated per row.

## Scope

- Measure first. Run `EXPLAIN ANALYZE` on the repository, issue and pull request searches against the seeded DB, with
  a custom plan and with a generic plan (`SET plan_cache_mode = force_generic_plan`).
- If the parse is repeated per row, compute the tsquery once (a CTE or a `CROSS JOIN LATERAL (SELECT … AS q)`) and use
  `q` in both the match and the rank. Keep the GIN index scan.

## Acceptance criteria

- [ ] The plans show that the `search_vector` GIN index is still used
- [ ] Results and their order are unchanged for the existing `search_prefix_test.go` cases
- [ ] The measurements are in the ticket's comments, whether or not code changed

## Verification

`make test-integration` for `internal/store` (search tests).

## Comments

2026-12-15 (wave 9 post-merge review): opened from the read-only review of the merged wave 9 PRs.

