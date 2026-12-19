# Large-diff note gone at 390; added files show a red −0

Created: 2026-12-19
Category: bug
Status: done

From the wave 12 re-score (audit.md, "Wave 12 re-score"): Codex finding 50 and Claude shard 6 finding 8 (`w12-commit-large-diff`, `w11-commit-outline`, `w12-commit-collapsed-all` at 390).

## Problem

A file collapsed for size shows "Large diff · 520 lines" at 1440 but the note is `max-sm:hidden`, so on a phone the file is simply collapsed with no reason. Files with only additions show a red "−0" beside the green count.

## Scope

- Below `sm` the note moves under the file name instead of hiding
- A zero deletion (or addition) count is omitted or rendered muted

## Acceptance criteria

- [x] At 390 a size-collapsed file says why in both themes
- [x] No red −0 on added-only files; mock and real match

## Comments

Claude, 2026-12-19: below `sm` the path and the note stack in one column, and `components.DiffCounts` leaves out a zero
side in the file header and the outline (the PR Files tab already did). Checked on a 520-line added file at 1440, 820
and 390 in both themes, real and mock: the note shows at every width and no `−0` is visible.
