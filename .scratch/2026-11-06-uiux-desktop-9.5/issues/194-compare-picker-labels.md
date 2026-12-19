# Compare picker labels change with width and truncate at 820

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex findings 13 and 14; Claude shard 3 (finding 22), shard 5 (4 and 5) and shard 7 (3). States `pull-new-compare`, `pull-new-compare-valid`, `pull-new-missing-base`, `w11-compare-branches`, `w11-pull-new-cross-fork`, `w12-pull-new-metadata`.

## Problem

The same fields read "Base branch (target)", "Head repository", "Head branch (yours)" at 1440 and "Into base branch", "From head repository", "Head branch" at 390. At 820 the head repository select cuts to "beatriz-fischer/br…" and the base to "no-such-base (mi…", hiding the repository name and the "(missing)" flag.

## Scope

- One set of picker labels at every width
- At 820 the selects stack or widen so repository names and the missing flag read in full

## Acceptance criteria

- [ ] Labels match at 1440, 820 and 390
- [ ] At 820 no repository name or missing flag is truncated
- [ ] Mock and real match in both themes
