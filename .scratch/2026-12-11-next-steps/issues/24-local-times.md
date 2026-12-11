# 24: Show times in the viewer's time zone and keep relative times live

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent

Spec: [spec.md](../spec.md) (Stream 4: phones, touch and editors)

Type: QoL · Effort: S · Evidence: verified in code

## Evidence

- `internal/view/timefmt/timefmt.go:12` formats `"Jan 2, 2006 15:04 UTC"`; relative times are rendered server-side and go stale
- 57 templates already emit `<time datetime>`; no `Intl.`/`toLocale` use

## User impact

Users outside UTC convert every timestamp in their head.

## What to build

- [ ] A small script turns `<time datetime>` into local absolute titles and refreshes relative text
- [ ] Server output unchanged when JS is off
