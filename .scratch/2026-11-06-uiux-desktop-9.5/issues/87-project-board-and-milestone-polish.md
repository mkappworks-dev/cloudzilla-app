# Project board cards and milestone pages

Created: 2026-12-14
Category: enhancement
Status: needs-triage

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

- [ ] Each item in Scope done
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 7 re-score): opened by ticket 22.
