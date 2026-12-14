# Projects list says "in Done" for a count of closed items

Created: 2026-12-14
Category: bug
Status: ready-for-agent

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-9-data-accuracy` | `.worktrees/fix+wave-9-data-accuracy` | — | polish (wave 9 findings) | S | Content +0.1, IA +0.05 |

## Problem

The Roadmap project on `swift-tracker` lists "8 items" and "Progress 1 of 4 in Done". Its board has 8 cards with 2 in
the Done column (`projects`, `project-board`). The number is `DoneCount` of `LinkedCount`: linked cards whose issue is
closed or pull request merged or closed (`internal/store/project_store.go:53`), here #9, which sits in In progress.
Ticket 81 (#388) put the "in Done" wording on it, so this is a wave 8 regression; before, it was a bare percentage.

## Scope

Pick one and make the label and number agree; the first matches the label ticket 81 chose and what the board shows:

- Count cards in the board's last column ("2 of 8 in Done"), or
- Keep the metric and say what it is ("1 of 4 linked items closed").

Update `counts_labels_test.go`, whose fixture happens to make both readings "2 of 8", with a case where they differ.

## Acceptance criteria

- [ ] The list's progress line matches what the board shows for the same project
- [ ] The `aria-label` on the progress bar says the same as the visible text
- [ ] The projects list mock in `mockups/` updated if the wording changes, checked at 1440 in light and dark

## Verification

Seeded throwaway server: `swift-tracker` Projects list beside the Roadmap board, both themes.

## Comments

2026-12-14 (wave 9 re-score): opened by ticket 22. Regression from ticket 81.
