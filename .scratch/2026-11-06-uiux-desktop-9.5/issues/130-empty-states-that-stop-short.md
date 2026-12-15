# Empty states that name the problem and not the next step

Created: 2026-12-15
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-10-content-and-forms` | `.worktrees/fix+wave-10-content-and-forms` | — | polish (wave 10 findings) | S | Edge +0.1 |

## Problem

`repo-transfers`: a bare "no transfers" card, no breadcrumb. `org-team`: "No repository left to add" reads as all repositories being assigned when none are available. `pulls`: "No open pull requests." with 1 draft and 3 merged and no hint of them. `repo-milestones-closed` is not reachable by URL in the harness, so its empty state is unchecked (Claude, Codex).

Shot names refer to the wave 10 capture; the screenshots are not kept in the repository.

## Scope

- Each empty state gets one line of why and one link of what next (back to Repositories, create a repository, show drafts and merged).
- Reword the team message: "No repositories available to add. Create one" with the link.
- Check the Closed milestones empty state in the next capture.

## Files

`repo_transfers.templ`, `org_team.templ`, `pulls.templ`, `milestones.templ`.

## Acceptance criteria

- [x] The states named above are fixed in light and dark at 1440
- [x] The matching page in `mockups/` changes in the same PR when the layout or copy does

## Verification

Seeded throwaway server, the named states at 1440 in light and dark, checked against the shot names above.

## Comments

2026-12-15 (wave 10 re-score): opened by ticket 22.

2026-12-15 (implementation): transfers gets a breadcrumb and a way back to Repositories; the team page says "No repositories in <org> are available to add" with a Create a repository link; an empty pull request tab names the states that hold pull requests ("Also here: 1 draft, 3 merged"); the Open milestones tab offers Create one to a writer and the Closed tab says where closed milestones go. `#closed` on the milestones page opens the Closed tab, so that state is reachable by URL for the next capture (it was checked here at 1440 in light and dark). Checked on a seeded throwaway server.
