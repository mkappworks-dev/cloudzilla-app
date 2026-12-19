# Separators dangle at line ends; footer version breaks mid-token

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex findings 23 and 39; Claude shard 1 (finding 11), shard 3 (35), shard 4 (16 and 37), shard 5 (11), shard 6 (17) and shard 7 (21). States `my-pulls`, `issues-list-dark-dividers`, `commit-add-only`, `w11-commit-outline`, `w11-issues-closed-reason`, `login`, `not-found` at 390.

## Problem

Meta lines wrap with a "·" at the end of a line or the start of the next ("siteadmin ·", "· opened 18 minutes ago"). The footer breaks the version as "v0.8.0- / 92-g6e11e609".

## Scope

- Separators attach to the following item and never start or end a line
- The footer version does not break inside the token; it gets its own line on phones

## Acceptance criteria

- [ ] At 390 no meta line starts or ends with a separator in the listed states
- [ ] The version reads on one line
- [ ] Mock and real match in both themes
