# Notification, pull request and search counts are missing edge-case tests

Created: 2026-12-15
Category: test
Status: done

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

- [x] Each of the four cases has a store test that fails if the predicate is loosened

## Verification

`make test-integration` for `internal/store`.

## Comments

2026-12-15 (wave 9 post-merge review): opened from the read-only review of the merged wave 9 PRs.


2026-12-15 (Claude): added four store tests, no production code changed; none of the cases exposed a bug.

- `TestNotificationStore_CountUnread_OneThreadMixingReadAndUnreadCountsOnceWhileAnyIsUnread`: two read and one unread row
  on one thread count 1, then 0 once the last is read.
- `TestNotificationStore_CountUnread_RowsWithoutASubjectKindCountEachOnTheirOwn`: three NULL-`subject_kind` rows plus one
  thread count 4 and equal `CountThreads`.
- `TestPullStore_CountOpen_LeavesOutDraftsClosedAndMerged`: two open, one draft, two merged and two closed give 2.
- `TestSearchUsersAndOrgs_KeepStopWordsInMixedQueries`: `"a <word>"` finds the org whose display name is "A <word> Club",
  and finds no user, since the stop word is part of a prefix match there.

Each failed against a loosened predicate: dropping `read = FALSE`, replacing `solo` with NULL, dropping either
`state = 'open'` or `NOT is_draft` from `CountOpen`, and stripping a leading "a " from the org or the user query.
