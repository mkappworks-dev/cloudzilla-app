# Mention notifications do not say what they are about

Created: 2026-12-22
Category: bug
Status: ready-for-agent

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex finding 4; Claude shard 8 (3). States
`w15-notification-folders-filtered`.

## Problem

A mention reads only "@alan-kowalski mentioned you". `NotifyMention` in `internal/service/notification_service.go`
stores no `SubjectTitle`, so the row falls back to the bare reason; every other thread notification stores one.

## Scope

- `NotifyMention` stores the thread title, for issues, pull requests and discussions
- The row for an older mention with no title falls back to the kind and number ("Issue #4")

## Acceptance criteria

- [ ] A new mention shows the thread title and number
- [ ] A test covers the stored title and the fallback
- [ ] Mock and real match in both themes
