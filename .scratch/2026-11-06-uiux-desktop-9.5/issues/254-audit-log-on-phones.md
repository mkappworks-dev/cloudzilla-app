# Audit log at 390 drops the IP address and sorting

Created: 2026-12-22
Category: bug
Status: ready-for-agent

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex finding 86; Claude shard 3 (29). States `audit-log`,
`w15-audit-filters-open` at 390.

## Problem

Tablet rows keep actor, IP and UTC time. At 390 the IP is gone and the sortable headings become one heading, "Entry".

## Scope

- The IP on the meta line at 390
- A compact sort control in place of "Entry"

## Acceptance criteria

- [ ] At 390 each entry shows its IP and the list can be sorted
- [ ] Mock and real match in both themes
