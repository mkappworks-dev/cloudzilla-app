# Pull request conversation shows why it is blocked only after the timeline

Created: 2026-12-15
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-10-pull-requests` | `.worktrees/fix+wave-10-pull-requests` | — | polish (wave 10 findings) | M | IA +0.1, Content +0.05 |

## Problem

The Files, Commits and Checks tabs of a blocked pull request show a "BLOCKED · Conflicts with main · requested changes" line under the title. The Conversation tab does not, so the header changes height by about 31 px between tabs and the reason is in the merge box below the whole timeline (`pull`, `pull-conflicts`, `pull-draft-conflicts`, `pull-unresolved-threads`, `pull-unresolved-threads-2`; both reviewers).

Two merge-box wordings also contradict each other: `pull-behind` says "Ready to merge: Nothing blocks this pull request" beside "2 behind the base branch", `pull-unresolved-threads` says "Ready to merge" with a neutral unresolved-thread row, and `pull-draft-conflicts` offers "Ready for review" while saying it can't merge until the conflicts are resolved.

Shot names refer to the wave 10 capture; the screenshots are not kept in the repository.

## Scope

- Show the same blocker line under the title on the Conversation tab, with a "Jump to merge box" link, so the header height is the same on all four tabs.
- Say "Ready to merge" only when no row is a blocker. When behind or with an unresolved thread that doesn't block, say what remains ("Ready to merge, 2 behind the base branch").
- On a draft with conflicts, put the conflict first and "Ready for review" second.

## Files

`internal/view/pages/pull_detail.templ`, `internal/view/pages/pull_chrome.templ`, `internal/view/components/mergeability_box.templ`, `mockups/` pull request pages.

## Acceptance criteria

- [x] The states named above are fixed in light and dark at 1440
- [x] The matching page in `mockups/` changes in the same PR when the layout or copy does

## Verification

Seeded throwaway server, the named states at 1440 in light and dark, checked against the shot names above.

## Comments

2026-12-15 (wave 10 re-score): opened by ticket 22.

2026-12-15 (Claude): done. The Conversation tab shows the same "Blocked" row as the other three, with a "Jump to merge box" link, so the nav sits at the same y on all four tabs (263 px at 1440 on a conflicted pull request). The green box says "Ready to merge" alone only when nothing remains, otherwise "Ready to merge, 3 behind the base branch, 1 unresolved thread". A draft with conflicts reads "Draft with merge conflicts" and the conflict note comes before Ready for review. `mockups/pr.html` carries the strip and both titles. Checked in light and dark at 1440 on a seeded throwaway server.
