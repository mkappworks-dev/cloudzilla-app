# Search ranking parses the query twice for every matched row

Created: 2026-12-15
Category: enhancement
Status: done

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

- [x] The plans show that the `search_vector` GIN index is still used
- [x] ~~Results and their order are unchanged for the existing `search_prefix_test.go` cases~~ (no code changed)
- [x] The measurements are in the ticket's comments, whether or not code changed

## Verification

`make test-integration` for `internal/store` (search tests).

## Comments

2026-12-15 (wave 9 post-merge review): opened from the read-only review of the merged wave 9 PRs.


2026-12-15 (Claude): measured, no code change. Scratch Postgres 18 with 2,001 repositories, 30,000 issues and 30,000 pull
requests, 3,000 of each matching the prefix `depl:*`, run with the same `WHERE … ORDER BY ts_rank(…) LIMIT 20` shape
as `SearchIssues`, `SearchPulls` and `SearchRepos` (viewer predicates left out; they are the same in every variant).

| Search       | Custom plan | Generic plan |
| ------------ | ----------- | ------------ |
| issues       | 3.0 ms      | 4.5 ms       |
| pull requests | 4.1 ms     | 5.6 ms       |
| repositories | 0.18 ms     | 0.39 ms      |

- **Custom plan** (`force_custom_plan`): the parameter is a known constant, so the planner folds the `CASE` to
  `'depl':*` and the tsquery is parsed once, in the index condition and in `ts_rank` alike.
- **Generic plan** (`force_generic_plan`): the `CASE` stays in the plan. The `search_vector` GIN index is still used
  (Bitmap Index Scan on `idx_issues_search`, `idx_pull_requests_search`, `idx_repositories_search`), and the index
  condition evaluates the tsquery once per scan. Only the `ts_rank` sort key repeats it, per matched row.
- Computing it once through `CROSS JOIN LATERAL (SELECT … AS q)` is flattened by the planner into the same plan (4.3 ms),
  so it needs `OFFSET 0` to stick; with that, issues drop from 4.5 to 3.7 ms. That is about 1 ms on 3,000 matched rows.

The app's `pgx` stdlib driver plans with the actual parameter for the first five executions of a statement and switches
to a generic plan only if it is no more expensive, so the per-row repeat is a bounded cost on very broad matches, about
0.3 µs per row. Not worth an `OFFSET 0` planner fence in three queries, so nothing changed.
