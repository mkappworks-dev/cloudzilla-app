# 01: Capped, cached ahead/behind counts

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: —

Spec: [../spec.md](../spec.md) (Branches). No UI in this ticket.

## What to build

- `CodeService.Divergence(ctx, repo, baseTip, tip plumbing.Hash, cap int) (ahead, behind int, capped bool, err error)` in a new
  `internal/service/code_service_divergence.go`. Ahead is `base..tip`, behind is `tip..base`. It reuses the paint-walk and
  `commitRange` machinery of `merge_base.go` / `commit_range.go` but stops once either side has visited `cap` commits
  (start at 2,000) and reports `capped`. `commitRange` itself stays exact and unchanged for its other callers
  (`Compare`, `APICompare`, mergeability, rebase).
- A cache keyed by the two hashes alone, with no repository ID and no TTL: a commit hash fixes its ancestry, so the
  answer for a pair of tips never changes. Bound it by entry count (a few thousand) and say in one line why a repo ID is
  deliberately absent, since `treeCacheKey` next door has one.
- `CodeService.DivergenceMany(ctx, owner, repoName, base string, tips []string)` resolving the tips from one opened
  repository, for the next ticket's page of rows. A tip equal to the base is `0, 0`; a branch with no common ancestor
  (`ErrNoCommonAncestor`) is an error the caller shows as "no shared history", not a failure of the whole call.
- A throwaway in-package benchmark on the 100k-commit fast-import repository (the harness in the ticket 117 comments), run
  on a git-archive export of main (before: `APICompare`'s two `commitRange` calls) and the worktree (after): one branch
  50 commits ahead and 20 behind, one branch at the root (worst case), and a same-second history. Record the numbers in
  this ticket's comments and settle the cap from them.

## Acceptance criteria

- [ ] Ahead, behind, equal, diverged and criss-cross histories give the counts `git rev-list --left-right --count` gives
- [ ] A history longer than the cap reports `capped` and the cap, not a partial exact-looking number; a same-second history
      does not read to the root
- [ ] The same pair on two repositories with identical commits hits the cache once (test)
- [ ] No existing `commitRange` caller changes behaviour (their tests pass untouched)
- [ ] Before/after numbers on the 100k-commit repository are in the comments, and a request-sized call (20 branches) stays
      under 2 s with a cold cache
- [ ] `golangci-lint` clean (`/Users/mk/go/bin/golangci-lint run`)
