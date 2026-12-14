# File list and blob header name the wrong last commit after a merge

Created: 2026-12-14
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-9-data-accuracy` | `.worktrees/fix+wave-9-data-accuracy` | — | polish (wave 9 findings) | M | Content +0.1, Edge +0.1 |

## Problem

On `siteadmin/swift-tracker`, the repository home and the tree view say `.gitignore`, `.cloudzilla` and `package.json`
were last changed by `2591b2c` "Add merge record helper" (beatriz-larsen, Apr 27), and the blob header for `.gitignore`
says the same. That commit changed only `src/record.ts`. `git log -- .gitignore` gives `ce4deab` "Initial commit", which
is also what the blame page shows, so two pages disagree about one file (`repo`, `tree`, `blob`, `blame`; both themes).

`2591b2c`'s only parent is the merge `e9bc3b9` (parents `ce4deab` and `7410b16`). The lookup is
`CodeService.lastCommitTouching` in `internal/service/code_service_tree_last_commit.go`, which takes the first commit
go-git's `Log` returns with a `PathFilter`. The commit straight after a merge is reported as touching paths it didn't
change.

Shot names refer to the wave 9 capture (evidence in [`../evidence/wave-9/`](../evidence/wave-9/)).

## Scope

- Make `lastCommitTouching` return the newest commit whose tree entry for the path differs from its first parent's,
  the way `git log -1 -- <path>` does, for files and directories.
- A test on a repository with a merge in history where a later commit leaves the path alone (the seed's
  `chore/merge-record` shape), covering the tree listing and `LastCommitForPath`.

## Acceptance criteria

- [x] The tree, repository home and blob header name the same commit as `git log -1 -- <path>` and as blame, on a
      history with merges
- [x] The tree cache key still invalidates on a new head; no extra walk per entry beyond what the fix needs (benchmark
      on the large-repo harness if the walk changes shape)
- [x] No visual change, so no mock update; the PR says so

## Verification

Seeded throwaway server (`cz-admin seed --users 12 --orgs 2 --repos 10`), `swift-tracker` home, tree and `.gitignore`
blob at 1440 in light and dark, compared with `git log -1 -- .gitignore` on the bare repository.

## Comments

2026-12-14 (wave 9 re-score): opened by ticket 22. The code was last changed in #374, so this predates wave 8; the wave
9 seed is the first capture whose history shows it.

2026-12-14 (implemented): `lastCommitTouching` now walks from the head, skipping a commit whose entry for the path matches one of its parents and following that parent alone, as `git log -1 -- <path>` does. The test builds the `chore/merge-record` shape; against the seed's 10 repositories (4 with merges) all 86 paths match native git. The tree cache key is unchanged and the walk reads one path per commit instead of diffing trees. No visual change, so no mock update.
