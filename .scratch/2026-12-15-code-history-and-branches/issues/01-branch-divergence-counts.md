# 01: Capped, cached ahead/behind counts

Created: 2026-12-15
Category: enhancement
Status: done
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

- [x] Ahead, behind, equal, diverged and criss-cross histories give the counts `git rev-list --left-right --count` gives
- [x] A history longer than the cap reports `capped` and the cap, not a partial exact-looking number; a same-second history
      does not read to the root
- [x] The same pair on two repositories with identical commits hits the cache once (test)
- [x] No existing `commitRange` caller changes behaviour (their tests pass untouched)
- [x] Before/after numbers on the 100k-commit repository are in the comments, and a request-sized call (20 branches) stays
      under 2 s with a cold cache
- [x] `golangci-lint` clean (`/Users/mk/go/bin/golangci-lint run`)

## Comments

2026-12-15 (implementation): `Divergence` is one paint walk from both tips (the `paintWalk` of `merge_base.go`, which
gained a `next` that returns the popped commit), not two `commitRange` calls. It stops like `commitRange`: nothing queued
is one side's alone, every queued commit is older than every one-sided commit popped, then `rangeWalkSlop` more pops. The
date check is load-bearing: git's merge-base rule alone (stop when nothing queued is one-sided) miscounts some
same-second histories, pinned by `TestDivergence_SameSecondTies`. The cap counts one-sided pops per side, plus pops below
the shared history; when it ends the walk, a side past the cap reads the cap and the other side reads the one-sided
commits it has popped (on an old fork with recent branch commits, those are the branch's own). A capped walk can't tell
"no shared history" apart, so `ErrNoCommonAncestor` comes only from an uncapped walk. The cache key carries the cap
alongside the two hashes, since a capped answer depends on it.

Benchmark: 100k-commit fast-import repository (main a minute apart, `feature` 50 ahead / 20 behind off `main~20`,
`at-root` at the first commit, 200 `b/NNN` branches of 1-3 commits forked every 500 commits), and a copy with every
commit in one second. One run each on an M5, repository opened and `CodeService` fresh per op (cold cache). Before is
`APICompare`'s two `commitRange` calls on a `git archive` export of `origin/main` (d201cd25).

| Shape | Before | After, cap 1,000 | After, cap 2,000 | After, cap 5,000 |
| --- | --- | --- | --- | --- |
| 50 ahead, 20 behind | 21 ms, 32 MB (50/20) | 19 ms (50/20) | 17 ms, 31 MB (50/20) | 22 ms (50/20) |
| Branch at the root | 5.71 s, 2.08 GB (0/99,999) | 45 ms (0/1,000+) | 73 ms, 51 MB (0/2,000+) | 169 ms (0/5,000+) |
| Same-second, 50 ahead, 20 behind | 5.73 s, 2.08 GB (50/20) | 45 ms (50/1,000+) | 81 ms, 52 MB (50/2,000+) | 167 ms (50/5,000+) |
| 20 branches (`b/000`-`b/019`, behind 0-9,500) | 5.01 s, 1.91 GB | | 0.92 s, 376 MB (`DivergenceMany`) | |

The cap stays at 2,000 (`DivergenceLimit`): a fully capped row costs ~75 ms cold, so a page of 20 worst-case rows is
~1.5 s, under the 2 s budget, while 5,000 would put it at ~3.4 s. The same-second history reads 50/2,000+ rather than
the exact 50/20, the cost the spec accepts so it never reads to the root.

