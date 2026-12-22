# Board at 820: "More columns" covers Done; phone stage strip

Created: 2026-12-22
Category: bug
Status: done

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex findings 80 and 81; Claude shard 2 (17), shard 4 (2),
shard 6 (1 and 2), shard 7 (29 and 30) and shard 8 (13 and 14). States `project-board`, `project-detail-board`,
`w12-board-stage-picker`, `w11-board-filter-hash`, `w14-board-label-menu-unknown`, `w15-board-filter-match-stage`.

## Problem

Ticket 210's cue floats over the Done header and hides its count (`boardScrollCue` in `project_detail.templ`). At 390 an
open Label menu covers the stage strip, other stages dim and the Done count is cut. At 1440 the menu covers "Dragging is
paused while filtered".

## Scope

- The stage picker also serves 820, or the cue leaves the column headers clear
- Stage counts fit the strip at 390 at readable contrast
- Open menus do not hide the paused note or the strip

## Acceptance criteria

- [x] At 820 every column header and count is readable or reachable from the picker
- [x] Mock and real match in both themes

## Comments

- Claude, 2026-12-22: The cue left the column headers clear rather than the stage picker serving 820, where a single
  full-width column would waste the space. It is now a row above the columns, with "Earlier columns" beside it. The
  filter summary sits above the menus at every width, and on phones an open menu pushes the stages down.
- Claude, 2026-12-22: After review, the summary row shows the card count when no filter is set, so the first tick does
  not push the open menu down. A tick that emptied the shown stage also closed the menu, on `main` too; that is fixed.
