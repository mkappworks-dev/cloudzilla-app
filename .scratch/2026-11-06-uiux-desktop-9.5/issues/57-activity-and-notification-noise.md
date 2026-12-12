# Activity grouping and notification indicators

Created: 2026-12-12
Category: enhancement
Status: ready-for-agent
Blocked by: 54

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-5` | `.worktrees/fix+uiux-polish-wave-5` | — | polish (wave 4 findings) | M | IA +0.2, Dark +0.1 |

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
- [ ] The collapse is a pure function over a fetched page, unit-tested for a run split by another event, a run of one, and two actors
- [ ] `FeedCounts` and the contribution heatmap still count rows
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-12 (wave 4 re-score): opened by ticket 22.

2026-12-13 (triage): ready-for-agent. Decisions:

- Collapse at render time, not write time. `Record` is fire-and-forget from unordered goroutines, so a write-time
  merge would race and would throw away history (and shrink the row counts that `FeedCounts` and the heatmap use).
- A function in `service/activity*` folds adjacent events on a fetched page with the same actor, type, repo and
  identifying payload (the pushed branch; none for star or fork) into one row with `Count`, the newest time shown and
  the oldest in the tooltip. A run split across a page boundary shows as two rows; accepted, pagination stays
  row-based.
- Notifications: one unread indicator, an accent-toned dot, in both themes; the same selected-row fill in light and
  dark. Inbox drops its count when it equals Unread.
- `Blocked by: 54`: both edit the time markup in `activity_row.templ`.

2026-12-13 (triage): all of 53–61 ship as one branch and one PR, `fix/uiux-polish-wave-5`, a commit per ticket in the order 53, 54, 55, 56, 57, 58, 59, 60, 61. `Blocked by` is that commit order. 60 stays its own commit so the vendored bundle can be reverted alone.
