# The notification bell's unread count may be slow for users with many unread rows

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent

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

- [ ] The before and after plans and timings are in the ticket's comments
- [ ] The count still equals the inbox's unread thread count; the existing equality test still passes
- [ ] Any new index comes in a migration with the next sequential number

## Verification

`make test-integration` for `internal/store` (notification tests), plus the EXPLAIN run above.

## Comments

2026-12-15 (wave 9 post-merge review): opened from the read-only review of the merged wave 9 PRs.

