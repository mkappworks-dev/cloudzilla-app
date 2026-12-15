# New pull request repeats one error three times and stops at dead ends

Created: 2026-12-15
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-10-pull-requests` | `.worktrees/fix+wave-10-pull-requests` | — | polish (wave 10 findings) | M | Edge +0.1, Content +0.1, Interaction +0.05 |

## Problem

On the compare form the same fact appears twice or three times: under the pickers ("There's no branch no-such-base in this repository") and beside the disabled buttons; `new-pull` adds "Comparing a → b", "main already has everything on this branch" and "Nothing to compare" (`pull-new-missing-base`, `pull-new-listing-failed`, `new-pull`; both reviewers). "Couldn't list branches, try again." names a recovery action but has no control for it (Codex, Claude). An empty repository (`pull-new-empty-repo`) says to push a commit and offers no link. The disabled Create buttons use a dashed, very faint border that reads as unfinished.

Shot names refer to the wave 10 capture; the screenshots are not kept in the repository.

## Scope

- One message per state, at the pickers; the buttons keep a short reason only ("Fix the branches above").
- Add a Retry button to the branch-listing failure that re-runs the compare and keeps the title and description.
- The empty-repository card links to the repository's push instructions.
- A solid, muted disabled style for Create pull request and Save as draft, shared with ticket 125.

## Files

`internal/view/pages/pull_new.templ`, `internal/view/pages/pull_compare.templ`, `internal/handler/pull_new_page_handler.go`, `mockups/pull_new.html`.

## Acceptance criteria

- [x] The states named above are fixed in light and dark at 1440
- [x] The matching page in `mockups/` changes in the same PR when the layout or copy does

## Verification

Seeded throwaway server, the named states at 1440 in light and dark, checked against the shot names above.

## Comments

2026-12-15 (wave 10 re-score): opened by ticket 22.

2026-12-15 (Claude): done. Each blocked state is said once, in the summary under the pickers; the buttons carry only "Fix the branches above", and "Comparing a → b" shows only for a loaded comparison. A listing failure has a Retry button that re-runs the compare in place and keeps the title and description. The empty-repository card links to the repository's page (`EmptyStateAction`, "See push instructions"). The disabled buttons use the solid style from ticket 125; this ticket adds none. A rejected submit whose message the summary already gives isn't repeated in an alert. `mockups/pull_new.html` adds `#norepo` and a Retry. Checked in light and dark at 1440.
