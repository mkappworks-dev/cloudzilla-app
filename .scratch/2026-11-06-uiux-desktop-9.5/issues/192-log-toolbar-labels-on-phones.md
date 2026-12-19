# Log toolbar icons have no visible names on phones

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex finding 7; Claude shard 4 (finding 4), shard 5 (32) and shard 7 (26). States `actions-run-log`, `w11-log-viewer-search`, `w14-log-viewer-next-match` at 390.

## Problem

Ticket 183 cut the toolbar to two rows by turning Expand all, Collapse all and Timestamps into bare double-chevron and clock icons beside "Aa" and the labelled Jump to failure. Their meaning is not visible.

## Scope

- Below `sm`, put Expand all, Collapse all and Timestamps behind one labelled overflow menu ("View"), or give them short visible labels
- Keep the two-row limit from ticket 183

## Acceptance criteria

- [ ] At 390 every toolbar control has a visible name or sits in a named menu, and the toolbar stays at two rows
- [ ] Mock and real match in both themes
