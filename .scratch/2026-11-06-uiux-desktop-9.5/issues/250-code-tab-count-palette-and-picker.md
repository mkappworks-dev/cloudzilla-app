# Search and pickers: "counted on open", weak selected rows

Created: 2026-12-22
Category: bug
Status: ready-for-agent

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex findings 42, 43 and 44; Claude shard 2 (35), shard 3
(37), shard 4 (13), shard 5 (26), shard 6 (14), shard 7 (27) and shard 8 (23). States `w15-code-search-empty`,
`code-search`, `search`, `command-palette`, `w14-command-palette-typed`, `w11-branch-picker-context`,
`w12-blob-files-open`.

## Problem

The Code tab says "counted on open" even when it is open and the result is known. The palette marks its active row with
a faint band and cuts a row at its footer. The current branch in the picker has only a grey background, and `main` sorts
near the bottom.

## Scope

- Show the count once the Code tab is open, and plainer words before that
- A strong marker on the active palette row; no half row at the footer
- A check on the current ref, and the default branch first

## Acceptance criteria

- [ ] An open Code tab with no results shows 0
- [ ] The selected row is clear in both themes without relying on the fill
- [ ] Mock and real match in both themes
