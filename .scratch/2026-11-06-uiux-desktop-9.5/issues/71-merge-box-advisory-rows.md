# Merge box: advisory rows say so, and the conflict row looks blocking

Created: 2026-12-14
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-7` | `.worktrees/fix+uiux-polish-wave-7` | — | polish (wave 6 findings) | S | Interaction +0.1, Content +0.1 |

## Problem

The merge box mixes blockers and notes without telling them apart (wave 6, both reviewers):

1. "Ready to merge" / "Nothing blocks this pull request" sits above an amber "N behind the base branch" row and an
   "N unresolved threads" row, so a reader can't tell whether those block (`pull-ready`, `pull-owner-open`,
   `admin-merge-box-ready`).
2. The unresolved-threads row is plain text: no link to the threads, which live on the Files tab
   (`mergeability_box.templ:181`).
3. "This branch has conflicts with main" uses the same amber warning icon as the merely-behind row
   (`mergeRowIcon(false)`, `mergeability_box.templ:202`), while the banner and header chip for the same state are red
   (`pull-conflicts`, `pull-draft-conflicts`, `admin-merge-box-conflicts`).

Shot names refer to the wave 6 capture (spec.md, Comments, 2026-12-14).

## Scope

- Rows that don't block read as notes: a muted icon and wording that says so (for example "2 unresolved threads ·
  not required to merge"), and the ready headline stays true.
- The unresolved-threads row links to the Files tab at the first unresolved thread.
- A blocking row (conflicts, a failing rule) uses the destructive icon; amber stays for advisory rows.

## Acceptance criteria

- [x] Each item in Scope done
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 6 re-score): opened by ticket 22.

2026-12-14 (triage): ready-for-agent. Decisions:

- The behind row never blocks (no rule kind covers it), so it becomes a note: a muted icon (new `mergeNoteIcon`, the same
  circle-i glyph as the unresolved-threads row's muted bubble) and the text "N commits ahead, M behind the base branch ·
  not required to merge" when behind > 0. Behind = 0 keeps the green check and the plain text. Update branch stays in the
  footer.
- The unresolved-threads note row (`data-merge-note="unresolved-threads"`) reads "2 unresolved threads · not required to
  merge" and links to the Files tab at the first unresolved thread: `FilesURL + "#thread-<id>"` (`view.ThreadDOMID`). The
  id comes from a new `PullReviewThreadStore.FirstUnresolved` (same filter as `CountUnresolved`, `ORDER BY t.id LIMIT 1`)
  exposed as `PullLineCommentService.FirstUnresolvedThread`, set in `pull_merge_inputs.go` beside `UnresolvedThreads` into
  a new `MergeabilityBoxData.FirstUnresolvedThreadID`. A rule-blocked row (`BlockerResolvedThreads`) is a blocking row
  and keeps its destructive icon. Check on the real Files tab that the anchor lands (collapsed file sections).
- Blocking rows use the destructive icon: `mergeRowIcon` grows a third form (`mergeBlockIcon`, red circle-x) for the
  conflicts row, `RuleBlocks`, "A reviewer requested changes" and the changes-requested rows. Amber `mergeRowIcon(false)`
  stays for the pending checks and reviews rows only (they wait, they don't fail).
- Component tests: behind note wording and icon, link target, conflict row's destructive icon, a rule block staying red.
- Mocks: `mockups/pr.html` (merge box rows) and the other mocks that embed the box, if any (grep `merge-box`).

2026-12-14 (triage): all of 71–78 ship as one branch and one PR, `fix/uiux-polish-wave-7`, a commit per ticket in number order. `Blocked by` is that commit order.

2026-12-14 (implemented): the behind row is a note (muted icon, "· not required to merge") whenever the branch is behind; the unresolved-threads note says the same and links to the Files tab at the first unresolved thread (`PullReviewThreadStore.FirstUnresolved`, `PullLineCommentService.FirstUnresolvedThread`, `MergeabilityBoxData.FirstUnresolvedThreadID`); the conflict row, branch protection rows and changes-requested rows use a new destructive icon (`mergeBlockIcon`), and amber stays for the pending checks and reviews rows. Component tests cover the note wording, the link target and the red rows; `mockups/pr.html` carries the same rows. Checked on the real app and the mock at 1440 in light and dark.
