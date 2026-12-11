# 16: Notification email: unsubscribe, footer and threading

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent

Spec: [spec.md](../spec.md) (Stream 3: tell the right people)

Type: gap · Effort: S · Evidence: verified in code

## Evidence

- `EmailService.Send` (`internal/service/email_service.go:40`) writes only From/To/Subject/MIME headers: no `List-Unsubscribe`, `Message-ID` or `In-Reply-To`
- `formatNotifEmail` (`:126-180`) has no footer link to settings or to mute the thread

## User impact

Recipients can't opt out from the mail, which hurts deliverability under Gmail and Yahoo bulk-sender rules, and every event arrives unthreaded.

## What to build

- [ ] Footer with links to the thread and `/settings#notifications`
- [ ] Stable `Message-ID` per thread with `In-Reply-To`/`References`
- [ ] `List-Unsubscribe` (a signed one-click mute link is M and may split out)
