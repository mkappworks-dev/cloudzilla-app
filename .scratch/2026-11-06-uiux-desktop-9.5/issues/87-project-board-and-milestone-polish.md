# Project board cards and milestone pages

Created: 2026-12-14
Category: enhancement
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/work-item-page-polish` | `.worktrees/fix+work-item-page-polish` | — | polish (wave 7 findings) | S | Visual +0.1, Content +0.1 |

## Problem

1. Card text breaks inside a word ("next c / ut"); cards have no move handle or named move action; overdue dates rely on a red date alone (`project-board`, `project-detail-cards`; both).
2. The Done column holds Open issues, and a Merged PR card sits in In progress (`project-detail-board`; Claude).
3. The milestone sidebar says "1 open issues" and states progress three times; Delete milestone is as heavy as Close; progress bars are a third of the card's width (`milestone`, `repo-milestones`; Claude).

Shot names refer to the wave 7 capture (spec.md, Comments, 2026-12-14).

## Scope

- Wrap on word boundaries; add a grip or a Move to column action; add an Overdue word beside a late date.
- Label columns as workflow stages without implying issue state, or explain the mismatch.
- Fix the plural; one progress statement; Delete as an outline; full-width bars.

## Acceptance criteria

- [x] Each item in Scope done
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 7 re-score): opened by ticket 22.

2026-12-14 (implemented): Board cards wrap on word boundaries (`break-words`; the description's `break-all` is gone). Writers get a grip button on every card that opens a "Move to column" menu naming the other columns, the keyboard and touch twin of dragging (`moveCard` in `kanban.js`, sharing `placeCard` with the drop handler); the remove button moves below it. A late date reads "· Overdue" beside the red date instead of a screen-reader-only word. Decision: the columns keep their names (they are user-defined) and a line under the project description explains that columns are workflow stages and a linked card's badge carries its own issue or pull request state. Milestones: the detail sidebar drops the "x / y issues closed" label (the bar, the percentage and a "Issues: n closed · n open" line remain), which also fixes "1 open issues"; Delete milestone is a transparent outline with a destructive border; the list's progress bars are full width.
