# Board filter: an active label missing from its menu

Created: 2026-12-19
Category: bug
Status: done

From the wave 13 re-score (audit.md, "Wave 13 re-score"): Codex finding 6 and Claude shard 5 finding 3 (`w11-board-filter-hash`).

## Problem

`#q=label:bug` filters the board to zero cards and the Label button reads "Label 1", but the open menu lists only existing labels, none checked, and nothing says `bug` does not exist. On phones the menu covers Clear filters.

## Scope

- An active value with no matching option shows in the menu as a checked "bug (no such label)" entry that can be unchecked
- The menu opens without covering the filter summary and Clear on phones

## Acceptance criteria

- [x] Every active filter value is visible and removable from its menu
- [x] At 390 Clear filters stays reachable with the menu open; mock and real match in both themes

## Comments

Claude, 2026-12-19: the entry reads "bgu (not on this board)", not "(no such label)": the menu lists the labels on
the board's cards, so a repository label no card carries would be named wrongly as missing. Assignee gets the same entry.
