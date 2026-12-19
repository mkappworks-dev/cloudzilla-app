# Compare picker and new pull request form on phones

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 13 re-score (audit.md, "Wave 13 re-score"): Codex findings 4 and 34; Claude shards 3 (finding 1), 4 (finding 7) and 5 (finding 8). States `w11-compare-branches`, `w11-compare-cross-fork`, `w11-compare-picker`, `w11-pull-new-cross-fork`, `pull-new-compare`, `pull-new-missing-base` at 390.

## Problem

At 390 the two-column picker truncates both repository names (`beatriz-fis…`), the COMPARE box runs past its card, the head repository select loses its right padding, and the ← arrow points at nothing once the fields stack. At 1440 the missing-base error pushes its select out of line with the others.

## Scope

- Below `sm` stack base above head with "into" / "from" labels instead of the arrow, full-width selects showing the whole owner/name
- Errors sit below their select without shifting the row's alignment at any width

## Acceptance criteria

- [ ] At 390 both repository names read in full and nothing overflows its card
- [ ] At 1440 the three selects stay aligned with an error showing
- [ ] Mock and real match in both themes
