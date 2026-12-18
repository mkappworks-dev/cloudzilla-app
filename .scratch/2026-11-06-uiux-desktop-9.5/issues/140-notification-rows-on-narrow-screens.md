# Notification rows on narrow screens

Created: 2026-12-18
Category: bug
Status: done

From the wave 11 re-score (audit.md, "Wave 11 re-score"): two Claude shards (`notifications`,
`w11-notifications-saved`, `w11-notifications-reason-menu` at 820 and 390).

## Problem

At 820 and 390 a notification row spends its width on the dot, checkbox, icon, avatar and "37 minutes ago", so the
subject truncates to about eight characters ("Roadma…", "Crash w…") and the title beside it never shows.

## Scope

- `notifRow`: below `lg` the subject and the title take a line each (both truncate on their own line).
- Below `sm` the actor avatar is hidden and the time is `timefmt.Short` ("38m", "5h", "3d", "Nov 4"); the full relative
  time stays from `sm` up, and the `<time>` carries the absolute time as its title.
- `timefmt.Short`, with a table test.
- `mockups/notifications.html` builds the same row (a `shortWhen` stands in for `timefmt.Short`).

## Acceptance criteria

- [x] At 390 the subject reads "Roadmap thoughts for …" and the title shows under it; at 820 both lines show
- [x] At 1440 the row is unchanged
- [x] Mock and real match at 1440, 820 and 390 in both themes

## Comments

2026-12-18 (triage): ready-for-agent.

**Claude, 2026-12-18.** On the throwaway server at 390 the subject went from "Roadma…" to "Roadmap thoughts for …" with
"@beatriz-larsen replied in a…" under it and "38m" at the right; at 820 likewise with the full time. At 1440 the page
differs from origin/main only in the time column, where the minute ticked over between the two captures.
