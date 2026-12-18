# Compare picker shows a head branch while asking for one

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 12 re-score (audit.md, "Wave 12 re-score"): Codex finding 2 and Claude shard 5 finding 5 (`w11-compare-picker`, all widths).

## Problem

With no head chosen, the Head select displays the first branch (`chore/draft-conflict-demo`) while the page says "Choose a head branch" and shows no comparison, and Swap is missing.

## Scope

- The Head select starts on an empty "Choose a branch" option until one is picked

## Acceptance criteria

- [ ] The picker never shows a selected-looking head when none is chosen
- [ ] Choosing a head shows the comparison as before; mock and real match in both themes
