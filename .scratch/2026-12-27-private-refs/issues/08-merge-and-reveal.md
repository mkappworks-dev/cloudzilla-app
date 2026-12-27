# 08: Merge and reveal

Created: 2026-12-27
Category: enhancement
Status: ready-for-agent
Blocked by: 07

Spec: [../spec.md](../spec.md) (Merging)

## What to build

- The confirmation in the merge dialog, `publish_private` on the API, and the stored answer for auto-merge and Stacks.
- Reveal, on the page and the API.
- Audit entries.

## Files

- `internal/handler/pull_merge*.go`, `internal/service/pull_service.go`, `stack_service.go`
- `internal/view/components/merge_stack.templ`, the merge dialog

## Acceptance criteria

- [ ] Every merge method is refused without the confirmation, on the web, the API, auto-merge and a Stack
- [ ] A merge of a visible pull request, and one into a branch on the same list, asks nothing
- [ ] After a merge the commits are visible as the method implies, and the pull request is not
- [ ] A pull request opened before the feature merges as before
