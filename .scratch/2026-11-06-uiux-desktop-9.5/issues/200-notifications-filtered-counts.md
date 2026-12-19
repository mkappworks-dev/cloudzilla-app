# Notifications: whole-inbox counts in filtered views, unexplained fractions

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex findings 29 and 30; Claude shard 1 (finding 25), shard 5 (17–19) and shard 6 (34). States `w11-notifications-saved`, `w11-notifications-search`, `w12-notifications-filtered-empty`, `w11-notifications-reason-menu`, `notifications` at 390.

## Problem

With two saved threads listed, the select-all row says "57 unread". The sidebar shows "0/57", "0/2" with no legend. A closed pull request gets a speech bubble while a closed issue gets a red circle. At 390 subject and reason truncate together, sometimes before the number.

## Scope

- Select-all counts what it would select
- Folder counts read as words or carry a legend ("0 of 57 match")
- One icon per subject type and state
- At 390 the subject keeps its number and the reason drops to its own line

## Acceptance criteria

- [ ] Filtered views count only their rows
- [ ] Icons match the subject type
- [ ] Mock and real match in both themes
