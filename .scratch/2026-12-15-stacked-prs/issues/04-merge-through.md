# 04: Merging a stack from any member

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: 03

Spec: [../spec.md](../spec.md) (Merging)

## What to build

- In-memory variants of the squash, merge-commit and rebase helpers (`code_service_merge.go`,
  `code_service_rebase.go`) that build on a given tip with a given merge base and return the result without moving a
  ref; the existing helpers call them.
- `StackService.MergeThrough(pr, strategy, actor)`, called from `mergePull` for stacked pull requests; unstacked ones
  merge as today.
- Pin each member's head once. Check each as a copy whose `BaseBranch` is the Bottom's base (`CheckMerge`,
  `mergeBlocks`) and check `AllowsStrategy`; a draft or any refusal answers `422` naming the member, nothing moves.
- Build member k on member k-1's result with member k-1's head as merge base; move the base once with `gitref.Move`.
- Per member: `merged_base_sha` = member k-1's head (Bottom: the tip it was built on), `merged_head_sha`,
  `merged_commit_sha`; then `mergePull`'s per-member tail (state, LFS links, merged event, webhook, notification,
  closing referenced issues, with closing keywords applied when the Bottom's base is the default branch). Push
  workflows and push mirrors once.
- Fast-forward only when every member is a fast-forward of the one below and the Bottom of its base.
- Above N: move the lowest member's base to the Bottom's base (`base_changed`), then `Cascade`.
- Delete branch on merge: delete after the cascade; `deletePullHead` and the Branches page delete refuse a branch that
  is an open stacked pull request's base.
- Hide Update branch on every member but the Bottom.
- The merge API response and `cz pr merge` output list every merged number.
- Docs: a "Stacks: merging" section in `docs/pr-merge.md`; the response change in `docs/api-reference.md`.

## Acceptance criteria

- [x] Merging the top of a three-member Stack merges all three in order, each strategy, and each member's Commits and
      Files tabs show only its own changes (integration tests)
- [x] Merging the middle merges two, retargets the third and restacks it (integration test)
- [x] A failing check or draft on member 1, or a disallowed strategy, refuses with nothing moved (integration tests)
- [x] Protection is read from the Bottom's base branch (service test)
- [x] "Closes #N" in a member above the Bottom closes the issue when the Stack lands on the default branch (service
      test)
- [x] With delete-on-merge the Child is on the new base before the Parent's branch goes; deleting a stacked base by
      hand is refused (integration tests)
- [ ] Update branch is absent on a non-Bottom member (templ test)

## Comments

Claude, 2026-12-22: the merge is `Handler.mergeStack` over `CodeService.MergeStack`, not `StackService.MergeThrough`:
its checks and side effects are the handler's `mergePull` ones, and `finishMerge` now holds the shared tail.
