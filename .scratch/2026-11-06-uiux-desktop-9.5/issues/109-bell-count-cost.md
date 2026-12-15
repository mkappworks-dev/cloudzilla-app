# The notification bell's unread count may be slow for users with many unread rows

Created: 2026-12-15
Category: enhancement
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `tech/wave-9-query-cost` | `.worktrees/tech+wave-9-query-cost` | — | polish (wave 9 review follow-ups) | S | — |

## Problem

Since #394 the bell calls `CountUnread`, which is `CountThreads(userID, unread, "")`
(`internal/store/notification_store.go:108`, `:327`). That is
`SELECT COUNT(*) FROM (SELECT DISTINCT repo_id, subject_kind, subject_id, solo FROM (threadRows…))`, so a sort or hash
over every unread row the user has, on every page render (`base_page.go`). It used to be a plain `COUNT(*)`. Nobody
has measured it.

## Scope

- Seed a user with about 5,000 unread notifications spread over about 300 threads on a throwaway DB, and record
  `EXPLAIN (ANALYZE, BUFFERS)` for the bell query.
- If it costs more than a few milliseconds, make it cheaper without changing the number. For example, use
  `COUNT(DISTINCT (…))` directly, add an index whose shape matches the grouping, or use a partial index on unread rows.
  Otherwise record the numbers and close the ticket.

## Acceptance criteria

- [x] The before and after plans and timings are in the ticket's comments
- [x] The count still equals the inbox's unread thread count; the existing equality test still passes
- [x] ~~Any new index comes in a migration with the next sequential number~~

## Verification

`make test-integration` for `internal/store` (notification tests), plus the EXPLAIN run above.

## Comments

2026-12-15 (wave 9 post-merge review): opened from the read-only review of the merged wave 9 PRs.


2026-12-15 (Claude): measured, no code change. Scratch Postgres 18, one user with 5,400 notifications: 4,629 unread over
387 threads (300 issue threads plus 87 NULL-`subject_kind` rows that count alone via `solo`), after `ANALYZE`.
`CountUnread` runs the existing `SELECT COUNT(*) FROM (SELECT DISTINCT … ) g` as a prepared statement:

| Query                                    | Plan                                                       | Execution       |
| ---------------------------------------- | ---------------------------------------------------------- | --------------- |
| current (`COUNT(*)` over `DISTINCT`)     | Seq Scan, 4,629 rows → HashAggregate → 387 rows            | 0.80–0.82 ms    |
| `COUNT(DISTINCT (…))` directly           | Seq Scan → Sort (626 kB, quicksort) → Aggregate            | 3.6–3.7 ms      |

Both return 387. The current form is already the cheaper one, and a few milliseconds is the threshold the ticket set, so
nothing is worth changing: `COUNT(DISTINCT row)` sorts instead of hashing and is about 4× slower. The planner chose a
sequential scan because the one seeded user owns the whole table; with other users' rows present it uses
`idx_notifications_user`, and the aggregate still runs over only this user's unread rows. No migration added.
