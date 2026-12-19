# Admin on phones: SSO fields, audit filters, users list

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex findings 75–77; Claude shard 3 (findings 4 and 31) and shard 6 (38). States `sso-settings`, `audit-log`, `admin-audit-log-filtered`, `admin-audit-log-filter-empty`, `admin-users`, `w11-admin-users-two-factor` at 390.

## Problem

At 390 the bind DN and host stay half-width and cut "cn=cloudzilla-sync". Audit filter selects take different widths and the Action select runs to the card edge; five filter rows fill the first screen. The users list drops sign-in method and creation date.

## Scope

- SSO fields stack full-width below `sm`
- Audit filters fold into the shared Filters sheet or align at one width
- Phone user rows keep sign-in method and created date as a second meta line

## Acceptance criteria

- [ ] At 390 no SSO example is clipped and the first audit entry shows on the first screen
- [ ] Mock and real match in both themes
