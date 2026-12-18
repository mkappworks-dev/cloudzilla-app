# Conflicts and unresolved markers on list rows

Created: 2026-12-18
Category: enhancement
Status: done

Blocked by: 01

Spec: [../spec.md](../spec.md).

## Scope

- `PullReviewThreadStore.CountUnresolvedByPullIDs` (`$N` params), exposed through `PullLineCommentService`.
- `service.PullListRow` gains `HasConflicts` and `UnresolvedThreads`, filled in `listRows` for open rows
  (`CodeService.Mergeability`, memoized).
- `/pulls`: `store.PullListItem` gains `CrossRepo` so the head ref is known; the handler fills the same two fields
  through a `PullService` method over the page's items.
- `components.PRListRowData` gains `Conflicts` and `Unresolved`; `PRListRow` draws a red "Conflicts" marker before the
  review badge and a muted "N unresolved" count before the comment count; the status cluster wraps
  (`flex-wrap`, no `shrink-0`) so it fits at 390px.
- `docs/list-pattern.md` or `docs/pr-merge.md`: what the row markers mean and cost.

## Acceptance criteria

- [x] A conflicting open pull request shows Conflicts on the repository list and on `/pulls`; merged and closed rows
      never do
- [x] Open rows with unresolved threads show the count; resolved threads don't count
- [x] Store integration test for the batched count; component test for both markers
- [x] Checked at 1440, 820 and 390 in light and dark on a throwaway server

## Comments

**Claude, 2026-12-18.** Live: after a commit on `main` added the same file as the head, `quiet-beacon#1` shows
Conflicts beside Changes requested and "2 unresolved" on the repository list and on its author's `/pulls`; `/pulls`
for `beatriz-fischer` shows "3 unresolved" on `brave-relay#2`. The status cluster wraps under the meta line at 390px,
no horizontal scroll at any width. `PullListItem.CrossRepo` reuses the `setHeadRepo` rule through `crossRepoColumn`.
