# Conflicts and unresolved markers on list rows

Created: 2026-12-18
Category: enhancement
Status: ready-for-agent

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

- [ ] A conflicting open pull request shows Conflicts on the repository list and on `/pulls`; merged and closed rows
      never do
- [ ] Open rows with unresolved threads show the count; resolved threads don't count
- [ ] Store integration test for the batched count; component test for both markers
- [ ] Checked at 1440, 820 and 390 in light and dark on a throwaway server
