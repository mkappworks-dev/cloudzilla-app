# 16: Notification email: unsubscribe, footer and threading

Created: 2026-12-11
Category: enhancement
Status: done

Spec: [spec.md](../spec.md) (Stream 3: tell the right people)

Type: gap · Effort: S · Evidence: verified in code

## Evidence

- `EmailService.Send` (`internal/service/email_service.go:40`) writes only From/To/Subject/MIME headers: no `List-Unsubscribe`, `Message-ID` or `In-Reply-To`
- `formatNotifEmail` (`:126-180`) has no footer link to settings or to mute the thread

## User impact

Recipients can't opt out from the mail, which hurts deliverability under Gmail and Yahoo bulk-sender rules, and every event arrives unthreaded.

## What to build

- [x] Footer with links to the thread and `/settings#notifications`
- [x] Stable `Message-ID` per thread with `In-Reply-To`/`References`
- [x] `List-Unsubscribe` (a signed one-click mute link is M and may split out)

## Comments

Claude (2026-12-11): Each email has its own `Message-ID`; `In-Reply-To`/`References` name a per-thread root,
`<repo-{id}/{kind}/{number}@host>`, so clients thread them. The signed one-click link is included (RFC 8058): it mutes
the thread, or turns off notification email for mail that names no thread, and GET shows a confirm page first. Links in
notification and digest email are now absolute.
