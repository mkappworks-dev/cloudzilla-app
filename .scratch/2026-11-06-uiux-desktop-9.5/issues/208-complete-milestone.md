# A complete open milestone opens on an empty list

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex finding 55; Claude shard 1 (finding 41), shard 2 (20) and shard 4 (6). States `milestone`, `milestones`, `repo-milestones`.

## Problem

A milestone at 100% (1 of 1 closed) stays Open and opens on "Open 0", whose panel says "No open issues in this milestone." Rows offer no edit or close action and no "ready to close" hint.

## Scope

- A complete milestone opens on its closed items or shows "All done" with Close milestone as the primary action
- Milestone rows get an actions menu (edit, close)

## Acceptance criteria

- [ ] A complete milestone never lands on an empty list
- [ ] Mock and real match in both themes
