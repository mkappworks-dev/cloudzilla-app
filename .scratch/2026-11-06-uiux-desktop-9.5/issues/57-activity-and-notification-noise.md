# Activity grouping and notification indicators

Created: 2026-12-12
Category: enhancement
Status: needs-triage
Blocked by: —

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/activity-and-notification-noise` | `.worktrees/fix+activity-and-notification-noise` | — | polish (wave 4 findings) | M | IA +0.2, Dark +0.1 |

## Problem

1. Activity feeds on home, the profile and `/activity` repeat identical rows ("starred plain-widget" nine times) and
   push real events down (`activity`, `home`, `user-profile`).
2. The notifications inbox marks unread three ways (a heavy bar, a dot, the row weight); in dark the bar is white, and
   selected rows get a bordered box where light uses a fill (`notifications`, `notifications-selected`).
3. Inbox and Unread show the same count with nothing saying why (wave 4, Claude).

Shot names refer to the wave 4 capture (spec.md, Comments, 2026-12-12).

## Scope

- Consecutive identical events by one actor collapse into one row with a count.
- One unread indicator, toned to the accent in both themes; the same selected-row treatment in light and dark.
- The tab counts say what they count, or Inbox shows no count when it equals Unread.

## Files

- `service/activity*`, `components/activity_row.templ`, `pages/notifications.templ`; mocks `activity.html`,
  `notifications.html`

## Acceptance criteria

- [ ] Each item in Scope done
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-12 (wave 4 re-score): opened by ticket 22.
