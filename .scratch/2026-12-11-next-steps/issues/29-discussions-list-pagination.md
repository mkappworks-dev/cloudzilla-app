# 29: Paginate the discussions list and batch its per-row queries

Created: 2026-12-11
Category: bug
Status: needs-triage

Spec: [spec.md](../spec.md) (Stream 5: scale and forge depth)

Type: bug · Effort: M · Evidence: verified in code

## Evidence

- `PageDiscussions` (`discussion_page_handler.go:55,77`) loads the list twice; `DiscussionStore.List` has no LIMIT and selects `body` (`discussion_store.go:93-105`)
- Per row it calls `Label.GetForDiscussion` and `ListReplies`, which loads every reply body to count them (`:109-117,235-240`)

## User impact

2 + 2N queries and every body in memory per page load; the page degrades linearly with discussion count.

## What to build

- [ ] `listquery` pagination like issues and PRs
- [ ] Counts with `GROUP BY`; labels and participants batch-loaded with `= ANY($1)`
