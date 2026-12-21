# Filter panels on phones blend into the list and have no Done

Created: 2026-12-22
Category: bug
Status: done

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex finding 69; Claude shard 4 (16), shard 5 (7), shard 7
(28) and shard 8 (30). States `issues-label-menu`, `pulls-label-menu`, `w14-issues-filters-open`,
`w14-my-pulls-filters-open`, `w15-issues-filters-open-with-values` at 820 and 390.

## Problem

The panel and the rows under it share nearly the same surface, most of all in dark, so half-covered labels read as
options. There is no Done or close control, and an open section keeps its chevron pointing down.

## Scope

- A raised surface and stronger edge for the panel in dark
- A Done control below `sm`
- The chevron follows the open section

## Acceptance criteria

- [x] At 390 in dark the panel edge is distinct from the rows
- [x] The panel closes from a visible control
- [x] Mock and real match in both themes

## Comments

Done also shows at 820, where the same panel opens. It submits a changed multi-choice section, as closing the section does.
