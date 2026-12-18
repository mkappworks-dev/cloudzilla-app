# Unresolved review threads in the conversation, and blocked markers on list rows

Created: 2026-12-18
Category: enhancement
Status: ready-for-agent

Parent: feature gap 2 of the wave 11 re-score ([audit](../2026-11-06-uiux-desktop-9.5/audit.md#feature-gaps)), and its
merge box finding ("green Ready to merge while the branch is behind and has unresolved threads"). Docs to read first:
[pr-merge](../../docs/pr-merge.md) (the merge box, review threads), [list-pattern](../../docs/list-pattern.md).

| Branch                            | Worktree         | PR title                                                                                  |
| --------------------------------- | ---------------- | ----------------------------------------------------------------------------------------- |
| `feat/pr-review-threads-timeline` | this T3 worktree | `feat(pulls): unresolved review threads in the conversation and blocked markers on list rows` |

One PR, one commit per ticket.

## Problem Statement

- **Open threads hide on the Files tab.** The Conversation tab lists a review's threads under that review, mixed with
  resolved ones and scattered through the timeline. Nothing near the merge box says which threads are still open, so
  a reader has to open Files changed and scroll for the blue counts.
- **List rows don't say a pull request can't merge.** A row shows review and check badges, but a pull request whose
  branch conflicts with its base looks like any other open row on the repository list and on `/pulls`.
- **The merge box shouts green with loose ends.** "Ready to merge, 2 behind the base branch, 1 unresolved thread" sits
  in a green header, so the remainder reads as fine print beside a success colour.

## Solution

1. **An "Unresolved conversations" entry at the end of the timeline** on an open pull request with at least one
   unresolved thread the viewer can see. One row per thread, oldest first: `path:line`, an excerpt of its first
   comment, who started it, the reply count, an Outdated pill when outdated, a link to `#thread-<id>` on Files changed,
   and **Resolve** for a viewer allowed to resolve it (the thread's starter, the pull request's author, writers).
2. **A Conflicts marker on list rows**: a red "Conflicts" marker (warning triangle and word, like "Changes requested")
   in the row's status cluster of an open pull request (draft or not) whose head conflicts with its base, on the
   repository list and on `/pulls`. Open rows with unresolved threads show a muted "N unresolved" count before the
   comment count. The status cluster wraps on phones instead of running off the row.
3. **A neutral Ready variant in the merge box**: when the box is Ready but carries notes (behind, unresolved threads no
   rule blocks on), the header is neutral instead of green. The icon and the Merge button stay green: nothing blocks.

## Decisions (settled by default on 2026-12-18; reopen any that is wrong)

- **At the end of the timeline, not at each thread's date.** The entry is about now, not about when a thread started.
  It is the last `<li>` of `#pr-timeline`, directly above the review prompt and the merge box, so the open work sits
  beside the merge decision. The per-review thread lists stay as they are (they include resolved threads, which is
  history).
- **The same visibility as the Files tab.** Threads come from `PullLineCommentService.ListThreads` and `ListByPull` for
  the viewer, so a thread of someone else's pending comments never shows, and a thread is listed only once it holds a
  published comment, the same rule as `CountUnresolved`. One read feeds both the per-review lists and the new entry.
- **Resolve posts the existing endpoint** (`POST …/review_threads/{id}/resolve`) with `hx-post` and reloads with a
  "Thread resolved" toast, like the merge box's actions. Without JavaScript the row's link still reaches the thread on
  Files changed; a no-JS Resolve form is out of scope (the endpoint answers JSON).
- **Merged and closed pull requests show no entry.** Their threads can still be resolved on Files changed, but nothing
  waits on them.
- **"Blocked" on a row is the existing badges plus Conflicts.** Changes requested, Review required and failing checks
  already draw on the row; a separate "Blocked" pill would repeat them. Conflicts was the missing blocker. Rules beyond
  reviews and checks (`require_resolved_threads`, signed commits, code owners) are not computed per row: each needs a
  branch protection lookup and a git walk per row, and the pull request page lists them.
- **Conflicts per row uses `CodeService.Mergeability`**, memoized per (repository, base tip, head tip), so a list pays
  for one in-memory merge per open pull request per push. Only open rows are checked; a failed check draws nothing.
  `/pulls` lists at most 100 rows, all of the viewer's own, so the same bound holds there.
- **The unresolved count is one batched query** (`PullReviewThreadStore.CountUnresolvedByPullIDs`), same rule as
  `CountUnresolved`: open threads with a published comment. It never blocks, so it is muted, not warning-coloured.
- **The neutral Ready header keeps its title**, "Ready to merge, 2 behind the base branch". Only the header background
  and title colour go neutral (`bg-muted/40`, `text-foreground`); a viewer without write access keeps "Ready, waiting
  for a maintainer". With no notes, Ready stays green.
- **Out of scope**: the PR sidebar on phones (`feat/phone-layouts`), notifications and branch rows
  (`fix/uiux-polish-wave-12`), a Conflicts filter qualifier on the list.

## Tickets

1. [Mock the three layouts](issues/01-mockups.md)
2. [Unresolved threads in the conversation timeline](issues/02-timeline-unresolved-threads.md)
3. [Conflicts and unresolved markers on list rows](issues/03-list-row-markers.md)
4. [Neutral Ready variant of the merge box](issues/04-merge-box-neutral-ready.md)
