# Log viewer toolbar on phones; current match unmarked

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 13 re-score (audit.md, "Wave 13 re-score"): Codex finding 40 and Claude shard 5 (findings 4 and 8). States `actions-run-log`, `w11-log-viewer-search`, `w11-log-viewer-failed-viewport` at 390.

## Problem

At 390 the log toolbar breaks into four rows and Previous and Next end up on different rows. Every search hit looks the same, so "1 of 2" has no visible current line, and Jump to failure does not mark where it lands.

## Scope

- Below `sm` the toolbar is two rows: search with its count and Previous/Next together, then the toggles
- The current match and the failure line get a distinct highlight

## Acceptance criteria

- [ ] At 390 the toolbar is at most two rows and the match buttons sit together
- [ ] The current match is visibly different from other hits in both themes; mock and real match
