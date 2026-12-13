# Repository heatmap prints its month labels twice

Created: 2026-12-13
Category: bug
Status: needs-triage

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-6` | `.worktrees/fix+uiux-polish-wave-6` | — | polish (wave 5 findings) | S | Visual +0.1 |

## Problem

The repository sidebar's 90-day Activity heatmap renders two staggered rows of month labels, "Sep Oct Nov Dec" above
"Oct Nov Dec", so the date axis reads as a rendering bug. Its empty cells are also barely visible in light mode (wave 5,
both reviewers; `repo-home`, `repo-fork-sync`, `repo-empty`). The month labels came with the wave 4 polish (#374).

## Scope

- One row of month labels, each at the column where its month starts, on the repository and profile calendars.
- Empty cells distinguishable from the card in light mode (the dark first step was fixed in #374).

## Acceptance criteria

- [ ] Each item in Scope done, with a component test on the label row
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Comments

2026-12-13 (wave 5 re-score): opened by ticket 22. Confirmed in the light `repo-home` shot.
