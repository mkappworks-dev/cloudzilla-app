# Admin users and audit log: key columns off-screen at 390

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 12 re-score (audit.md, "Wave 12 re-score"): Codex finding 4; Claude shards 2 (findings 4–5) and 6 (finding 8). States `admin-users`, `w11-admin-users-two-factor`, `w12-admin-invitations`, `audit-log` at 390 (and the end of the users table at 820).

## Problem

Ticket 143 made these tables scroll, but at 390 the first screen still shows only User and Email (users) or Time and Actor (audit log). Role, status, 2FA, the action and its target sit behind a faint fade, so a row cannot be read without scrolling sideways. At 820 the audit Details value breaks a character per line.

## Scope

- Below `sm` each users row stacks: name and email, then role, status and 2FA badges under the name
- Below `sm` each audit row leads with action and target, then actor and time
- Details never breaks a short value per character at 820

## Acceptance criteria

- [ ] At 390 every users row shows role, status and 2FA without horizontal scrolling
- [ ] At 390 every audit row shows action, target, actor and time
- [ ] 1440 unchanged; mock and real match in both themes
