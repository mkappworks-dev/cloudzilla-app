# 04: Merge box entry and fallbacks

Created: 2026-12-15
Category: enhancement
Status: done
Blocked by: 02

Spec: [../spec.md](../spec.md) (Merge box). Mock: the conflict box in [pr.html](../../../mockups/pr.html)
(`#merge=conflicts`, `#head=fork`).

## What to build

- `MergeabilityBoxData.CanResolveConflicts` and `ResolveConflictsNote`, filled in `pull_merge_inputs.go` next to
  `CanUpdateBranch`: a writer on an open, content-writable, same-repository pull request, draft or not, whose conflicts
  `PullConflicts` can express. Otherwise the note: the fork sentence for a cross-repository pull request ("The head
  branch is in a fork, which Cloudzilla never writes to, so the conflicts can't be resolved here."), or the cause from
  `Unresolvable` naming the file.
- `components/mergeability_box.templ` `conflictGuidance`: a **Resolve conflicts** link above the command steps
  (also under a draft's header), the note when there is no link, the steps unchanged. Update the comment saying there is
  no in-browser editor.
- `docs/pr-merge.md` "Conflicts" paragraph: the button, and the editor sentence replaced.
- Update `mockups/pr.html` if the real markup differs.

## Acceptance criteria

- [x] A writer sees the button on an open and a draft pull request; a reader, a fork pull request and a closed one do
      not (templ tests)
- [x] An unresolvable kind shows the note naming the file and still shows the command steps
- [x] `PullConflicts` is read for the merge box only when a writer faces conflicts on an open same-repository pull request, so other tabs and viewers pay nothing
- [x] The merge box test matrix in `pull_merge_box_test.go` is extended; docs updated
- [x] Real page checked at 1440, light and dark
