# 05: Closing a member, out of date and auto-merge triggers

Created: 2026-12-15
Category: enhancement
Status: done
Blocked by: 04

Spec: [../spec.md](../spec.md) (Closing and branches, Auto-merge)

## What to build

- Closing member N removes it (`unstacked`); its Child's base moves to N's base (`base_changed`) and `Cascade` restacks
  it with `oldBase` = N's head, so N's commits leave it. A two-member Stack dissolves. Reopening doesn't rejoin.
- `StackService.OutOfDate(pr)`: true when the Parent's head isn't `stack_base_sha`; false for the Bottom; computed at
  render time.
- Auto-merge on member N fires only when 1..N can all merge, and merges them through `MergeThrough`.
- `tryAutoMerge` also runs for armed members above a member whose check (`commit_status_handler.go`) or review
  (`pull_review_handler.go`) changed.
- Auto-merge stays armed when a member below merges, closes or the Stack dissolves; a draft below blocks without
  disarming.
- Docs: closing and auto-merge in the "Stacks" section of `docs/pr-merge.md`.

## Acceptance criteria

- [x] Closing the middle member retargets its Child and removes the closed member's commits from it (integration test)
- [x] Closing the Bottom makes the next member the Bottom (service test)
- [x] A push to the Parent makes the Child out of date; a Restack clears it; the Bottom is never out of date (service
      tests)
- [x] Auto-merge armed on the top fires when member 1's check goes green, merging all members (service test)
- [x] Auto-merge stays armed after a member below closes, and a draft below blocks it (service tests)

## Comments

Claude, 2026-12-22: out of date is "the branch lacks commits of the one below", read from git, rather than
`stack_base_sha` differing from the Parent's head, which a Child rebased by its author would wrongly fail.
