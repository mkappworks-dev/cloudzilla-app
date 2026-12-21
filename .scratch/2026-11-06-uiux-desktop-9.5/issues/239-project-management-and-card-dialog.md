# Projects: Close is the only page action; card dialog does not say it saves

Created: 2026-12-22
Category: enhancement
Status: ready-for-agent

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex findings 31 and 32; Claude shard 4 (3, 5, 6 and 7).
States `project-detail-board`, `project-detail-cards`, `project-card-move-menu`, `w15-project-edit-dialog`.

## Problem

Close project is the only visible page action, with no Edit beside it. The card dialog mixes inline edits with no save
status, and Delete leads its footer. The card menu moves between columns only.

## Scope

- A project menu with Edit, Close and Delete, as on the list
- The card dialog says when a change is saved; Delete moves to the far end
- The card menu also moves a card up, down, to the top and to the bottom

## Acceptance criteria

- [ ] A project can be edited from its board
- [ ] A card can be reordered without dragging
- [ ] Mock and real match in both themes
