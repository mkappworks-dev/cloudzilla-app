# Admin users and audit log: columns hidden at 820

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 13 re-score (audit.md, "Wave 13 re-score"): Codex finding 2; Claude shards 2 (finding 6) and 5 (finding 8). States `admin-users`, `w11-admin-users-two-factor`, `audit-log` at 820.

## Problem

Ticket 154 stacked the rows on phones, but at 820 the tables still scroll sideways: Created and sign-in method (users) and IP (audit log) sit behind a fade.

## Scope

- From `sm` to `lg` use the stacked row layout (or drop the lowest-value column into the row's second line) so every field shows without horizontal scroll

## Acceptance criteria

- [ ] At 820 every users and audit field is visible without scrolling in both themes
- [ ] 390 and 1440 unchanged; mock and real match
