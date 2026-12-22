# Notifications on phones: header, titles, folder counts and lost links

Created: 2026-12-22
Category: bug
Status: done

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex findings 54–56; Claude shard 1 (22), shard 5 (35 and
36), shard 6 (29) and shard 8 (4). States `notifications`, `w11-notifications-saved`, `w11-notifications-search`,
`w12-notifications-filtered-empty`, `w15-notification-folders-filtered` at 390 and 820.

## Problem

At 390 "Mark all as read" wraps against its border and the total wraps beside it. Subjects and reasons both end in an
ellipsis. With a filter on, "3 of 109" and "0 of 0" push Saved out of the strip. Notification settings and Keyboard
shortcuts, in the desktop sidebar, are missing.

## Scope

- A short label or a second row for Mark all as read below `sm`
- Subjects take two lines below `lg`
- Filtered folders show one number except the selected one
- Notification settings is reachable at 390 and 820

## Acceptance criteria

- [x] At 390 no label wraps inside a button and Saved is visible with a filter on
- [x] Mock and real match in both themes

## Comments

Also fixed on the way: the bulk bar broke its labels at 390 (icons below `lg`), and on touch at 820 the row actions
covered the "N updates" pill and the avatar, both now hidden there. The settings link was already in the sidebar at 820.
