# 02: Commit a conflict resolution

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: 01

Spec: [../spec.md](../spec.md) (Resolve conflicts, Implementation Decisions)

## What to build

The write path, usable from JSON before any page exists.

- `CodeService.ResolvePullConflicts(ctx, owner, repo, base, head, baseTip, headTip, author, message, resolutions,
  check)`: recomputes the conflict set at the pinned tips and refuses a mismatch; applies one resolution per path
  (`head`, `base`, `delete`, or `content` up to 1 MiB) over the auto-merged files; writes the tree with `buildTree`
  and a commit with parents head then base, default message `DefaultUpdateBranchMessage`; runs `RefCheck`; moves the
  head branch with `gitref.Move` against `headTip`. A moved base tip is refused too. Errors: `ErrRefMoved` (409),
  a path-set mismatch, a kind it refuses, or oversize content (422).
- `POST /api/repos/{o}/{r}/pulls/{n}/resolve-conflicts` in `pull_handler.go` beside `UpdatePullBranch`, same gates
  (`contentWritableRepoJSON`, `repo:write` token scope, open pull request, not `CrossRepo` → 422 with
  `crossRepoUpdateMessage`), allowed on a draft, `pushCheck` for the head branch, `PushService.AfterWebCommit`.
  JSON body `{base_sha, head_sha, message, resolutions: [{path, choice, content}]}`; JSON `200` with `head_sha`, HTMX
  `204`. Route in `internal/router/router.go`.
- `docs/api-reference.md` and `docs/pr-merge.md`.

## Acceptance criteria

- [ ] The commit's parents are head then base and its tree has every resolution; `Mergeability` then reports no
      conflicts and each merge strategy succeeds (service test)
- [ ] A moved head or base tip is 409 and moves no ref; a path set that isn't the conflict set is 422 (service tests)
- [ ] A reader is 403, an unauthenticated caller 401, a fork pull request 422, a closed pull request 422, an archived or
      mirror repository refused as for Update branch (handler tests)
- [ ] A protected head branch's rules apply (`pushCheck`); the push side effects run (CI queued, webhook, head SHA
      updated)
- [ ] A `content` resolution over 1 MiB is 422
- [ ] Docs updated
