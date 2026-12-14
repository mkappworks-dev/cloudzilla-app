# Repository heatmap prints its month labels twice

Created: 2026-12-13
Category: bug
Status: done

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

- [x] Each item in Scope done, with a component test on the label row
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Comments

2026-12-13 (wave 5 re-score): opened by ticket 22. Confirmed in the light `repo-home` shot.

2026-12-13 (triage): ready-for-agent. Decisions:

- Cause: `pages/repo.templ:377` draws its own month row (`heatmapMonthLabels()`, `repo.templ:541`, four evenly spaced
  names) above `components.HeatmapLarge`, which has drawn per-column labels (`heatmapWeekMonthLabels`) since #374.
  Delete the page's row and its helper; the profile (`user.templ:208`) already shows one row.
- Light empty cells: raise the contrast of `heatmap-cell-0` in light only.

2026-12-13 (triage): all of 63–70 ship as one branch and one PR, `fix/uiux-polish-wave-6`, a commit per ticket in number order. `Blocked by` is that commit order.

2026-12-14 (implemented): Deleted the page row and `heatmapMonthLabels()` from `pages/repo.templ`, so `HeatmapLarge`'s per-column row is the only one (render test added). Light `heatmap-cell-0` now uses a new `--heat-0` token (about 1.6:1 against the card); dark keeps the muted fill. The standing mocks already showed one row, so none needed editing; checked `repo.html` and `profile.html` at 1440 in both themes.
