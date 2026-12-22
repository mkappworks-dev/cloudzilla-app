# Mention notifications do not say what they are about

Created: 2026-12-22
Category: bug
Status: done

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex finding 4; Claude shard 8 (3). States
`w15-notification-folders-filtered`.

## Problem

A mention reads only "@alan-kowalski mentioned you". `NotifyMention` in `internal/service/notification_service.go`
stores no `SubjectTitle`, so the row falls back to the bare reason; every other thread notification stores one.

## Scope

- `NotifyMention` stores the thread title, for issues, pull requests and discussions
- The row for an older mention with no title falls back to the kind and number ("Issue #4")

## Acceptance criteria

- [x] A new mention shows the thread title and number
- [x] A test covers the stored title and the fallback
- [x] Mock and real match in both themes

## Comments

Discussion replies send no @-mention notifications at all, so there was no discussion write path to fix. `NotifyMention`
takes the title for any thread kind, and an untitled discussion mention falls back to "Discussion #4". The mention email
used the generic "New notification" text; it now names the thread as well.
