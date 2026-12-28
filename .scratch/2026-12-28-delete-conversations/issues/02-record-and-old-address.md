# 02: The record, numbers and the old address

Created: 2026-12-28
Category: enhancement
Status: ready-for-agent
Blocked by: the feed fix (`fix/activity-feed-leaks`) merged

Spec: [../spec.md](../spec.md)

## What to build

- Migration 219, `DeletedConversationStore`, and numbering that counts the records.
- `410` with the deleted page or JSON, or the unchanged missing answer, on every route of an item.

## Files

- `internal/db/migrations/219_*.sql`, `internal/store/{issue,pull,discussion}_store.go`, `internal/handler/*_page_handler.go`, `internal/router/private_leak_test.go`

## Acceptance criteria

- [ ] The highest number is not reused, for each kind
- [ ] A hidden item answers byte for byte like a number never used
- [ ] An administrator sees who deleted it; a reader sees the date
