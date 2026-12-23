# 03: Restack engine, cascade, approvals and the Restack endpoint

Created: 2026-12-15
Category: enhancement
Status: done
Blocked by: 02

Spec: [../spec.md](../spec.md) (Restack engine, Approvals, Permissions and scopes)

## What to build

- `CodeService.RestackBranch(repo, child, oldBase, newBaseTip, pinnedHead)`: replay `commitRange(oldBase, childHead)`
  onto `newBaseTip` with `mergeTreesNoConflict`, as `RebaseMergePullRequest` does; authors and messages kept, instance
  committer and signature; move the Child's branch through `gitref.Move` pinned to the head it read. `oldBase` is the
  Child's `stack_base_sha`.
- No rewrite when the Child's head branch matches a `block_force_push` rule or the repository is read-only.
- Needs restack with `restack_reason` on a conflict (the path), a merge commit in range, or a protected or read-only
  branch; nothing moves. `ErrRefMoved`: no change.
- Success: clear `needs_restack`, set `stack_base_sha` to the new base tip, run `PushService.AfterWebCommit`.
- `StackService.Cascade(stack, fromPosition, actor)`: restack each member from `fromPosition` up onto the new head of
  the one below, stopping at the first that fails.
- Approvals: fingerprint the Child's diff (sorted per-file patch IDs) before and after; when equal, move reviews whose
  `commit_sha` was the old head to the new head.
- Record `restacked` and `needs_restack` (ticket 02's helper).
- `POST /api/repos/:owner/:repo/pulls/:number/restack`: `CanWrite`; restacks a non-Bottom member onto its Parent's
  current head and cascades above it; `409` when already up to date or for the Bottom, `422` with the reason when it
  can't; 204 for HTMX. `scope.go`: an explicit `restack` case returning `writeScopes`, beside `update-branch`.
- Docs: the endpoint in `docs/api-reference.md`; the scope row in `docs/access-control.md`; a "Stacks: restack"
  section in `docs/pr-merge.md`.

## Acceptance criteria

- [x] Restack after a Parent gained commits replays only the Child's commits (integration test)
- [x] Restack after the Parent was force-pushed still replays only the Child's commits (integration test)
- [x] A conflict, a merge commit in range and a `block_force_push` head branch each set Needs restack with the reason
      and move no ref (integration tests)
- [x] A Child pushed mid-restack is left alone (integration test)
- [x] The cascade restacks three members and stops at a conflict, leaving the one above out of date (integration test)
- [x] Approvals move when the diff is unchanged and go stale when it changed, under `ignore_stale_approvals`
      (service tests)
- [x] Restacked commits are instance-signed under `require_signed_commits` (integration test)
- [x] Endpoint status codes; `pulls:write` is refused and `repo:write` admitted (handler and scope tests)

## Comments

Claude, 2026-12-22: differs from the ticket in three places.

- The approval fingerprint compares path, mode and content of every changed file before and after, not patch IDs. It is
  stricter, and the replay is file-level, so a clean one always matches.
- A push rule that refuses the acting user also marks Needs restack, and admin bypass doesn't apply.
- A push that puts a branch back on its base clears Needs restack (`HeadPushed`); no ticket said what did.
