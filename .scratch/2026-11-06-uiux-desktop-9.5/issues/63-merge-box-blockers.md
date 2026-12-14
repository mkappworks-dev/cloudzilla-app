# Merge box and header name every blocker

Created: 2026-12-13
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-6` | `.worktrees/fix+uiux-polish-wave-6` | — | polish (wave 5 findings) | S | Interaction +0.2, IA +0.1 |

## Problem

The pull request page understates what stands between a branch and a merge (wave 5, both reviewers):

1. The merge box puts a green check on "3 commits ahead, 7 behind the base branch", so a stale branch reads as a pass
   (`pull-ready`, `pull-conflicts`, `pull-changes-requested`).
2. "Ready to merge" shows while the Files tab reports unresolved review threads, and the box never mentions them.
3. The header's BLOCKED line names one reason: a draft with conflicts and requested changes says only "Draft", while
   the merge box lists all three; the Files tab surfaces none of the others (`pull-draft-conflicts`,
   `pull-draft-conflicts-files`).
4. A closed pull request still shows "1 unresolved" (`pull-closed`, `pull-closed-files`).

Shot names refer to the wave 5 capture (spec.md, Comments, 2026-12-13).

## Scope

- Behind the base branch is a neutral or warning row, not a pass; Update branch stays beside it.
- Unresolved threads appear in the merge box as their own row (a blocker when branch protection requires resolution,
  otherwise a note).
- The header lists every blocker the merge box lists, on Conversation and Files alike.
- Closed and merged pull requests drop the unresolved count.

## Acceptance criteria

- [x] Each item in Scope done
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-13 (wave 5 re-score): opened by ticket 22.

2026-12-13 (triage): ready-for-agent. Decisions:

- The behind row's icon is hard-coded: `mergeability_box.templ:148` renders `mergeRowIcon(true)` for
  `aheadBehindDescription`. Behind > 0 gets the neutral or warning icon; behind = 0 keeps the check.
- `MergeBlockers` (`components/merge_blockers.go:38`) returns only Draft for a draft, on purpose ("stop the list early
  exactly where the box stops"). Since ticket 53 the box shows a draft's conflicts and resolve steps too, so the strip
  lists Draft first, then the other blockers. Update the function comment with it.
- Unresolved threads: `RequireResolvedThreads` already blocks through `RuleBlocks` when a branch protection rule asks
  for it. Without the rule, add a non-blocking note row ("2 unresolved threads") to the box; "Ready to merge" stays.
  `data.Unresolved` is already counted in `pull_tabs_page_handler.go:236`.
- `blockerStrip` already returns nil for a closed or merged pull request; the stray count is the Files tab's
  "N unresolved" (`pr_files.templ:59`). Hide it unless the pull request is open.
- Component tests for the behind row, the draft strip and the note row.

2026-12-13 (triage): all of 63–70 ship as one branch and one PR, `fix/uiux-polish-wave-6`, a commit per ticket in number order. `Blocked by` is that commit order.

2026-12-14 (implemented): the behind row takes the warning icon when behind > 0; the box adds an "N unresolved threads" note row (skipped when a branch protection rule already blocks on them, counted by a new `PullLineCommentService.CountUnresolved`); `MergeBlockers` lists Draft first and then the other blockers; the Files tab drops the unresolved count unless the pull request is open. Component tests cover the behind row, the draft strip and the note row. Only `mockups/pr.html` changed (behind icon, note row, draft-with-conflicts strip); the files mock models only the open state, so it has no closed or draft variant to update.
