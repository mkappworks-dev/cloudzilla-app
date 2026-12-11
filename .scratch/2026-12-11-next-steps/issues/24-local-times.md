# 24: Show times in the viewer's time zone and keep relative times live

Created: 2026-12-11
Category: enhancement
Status: done

Spec: [spec.md](../spec.md) (Stream 4: phones, touch and editors)

Type: QoL · Effort: S · Evidence: verified in code

## Evidence

- `internal/view/timefmt/timefmt.go:12` formats `"Jan 2, 2006 15:04 UTC"`; relative times are rendered server-side and go stale
- 57 templates already emit `<time datetime>`; no `Intl.`/`toLocale` use

## User impact

Users outside UTC convert every timestamp in their head.

## What to build

- [x] A small script turns `<time datetime>` into local absolute titles and refreshes relative text
- [x] Server output unchanged when JS is off

## Comments

2026-12-11 (Claude): `static/local-time.js` rewrites `DateTime` text and every absolute title to the viewer's zone and
refreshes relative text each minute. A `Clock` under a day heading keeps its UTC text (a local clock could fall on
another day) and gains a local title; a bare calendar day (`datetime="2026-12-04"`) is left alone. Checked in
America/Los_Angeles and Asia/Kolkata, and with JS off.
