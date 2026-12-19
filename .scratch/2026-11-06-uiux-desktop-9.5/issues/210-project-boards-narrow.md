# Project boards at 820 and 390; project rows

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex findings 58 and 59; Claude shard 2 (findings 21 and 23), shard 6 (1 and 2) and shard 7 (14). States `project-board`, `project-detail-board`, `w11-board-filter-hash`, `w14-board-label-menu-unknown`, `w14-projects-row-menu`, `projects`.

## Problem

At 820 the third column is cut with no cue and Add column is off-screen. At 390 a filter that matches one card in In progress still shows To do with "No matching cards". The project row menu holds only "Delete project…", and phone rows drop the progress line.

## Scope

- Board overflow at 820 shows a cue
- With a filter on a phone, the stage picker shows match counts and opens on the first stage with matches
- The row menu gets Edit and Close/Reopen beside Delete; a compact progress line stays at 390

## Acceptance criteria

- [ ] A filtered phone board shows where its matches are
- [ ] No row menu holds only a destructive item
- [ ] Mock and real match in both themes
