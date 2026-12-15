# Notification, pull request and search counts are missing edge-case tests

Created: 2026-12-15
Category: test
Status: ready-for-agent

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `tech/wave-9-query-cost` | `.worktrees/tech+wave-9-query-cost` | — | polish (wave 9 review follow-ups) | S | — |

## Problem

#394 changed three counts without tests for these cases:

1. A thread with both read and unread rows: `CountUnread` must count it once, and only while an unread row remains.
2. Notifications with a NULL `subject_kind`: each one counts on its own through `solo`.
3. The pull request tab count (`CountOpen`, `internal/store/pull_store.go`) with closed and merged rows present, not
   only open and draft rows (`internal/store/list_filtered_test.go`).
4. A mixed query of a stop word and a real word ("a tracker") against `SearchUsers` and `SearchOrgs`, which do not use
   `searchTSQuery`, as a regression guard.

## Scope

Tests only. Fix any bug a test exposes in the same commit.

## Acceptance criteria

- [ ] Each of the four cases has a store test that fails if the predicate is loosened

## Verification

`make test-integration` for `internal/store`.

## Comments

2026-12-15 (wave 9 post-merge review): opened from the read-only review of the merged wave 9 PRs.

