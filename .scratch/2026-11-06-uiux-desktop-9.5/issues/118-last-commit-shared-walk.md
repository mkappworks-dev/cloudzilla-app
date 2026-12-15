# Listing a wide directory walks the whole history once per untouched entry

Created: 2026-12-15
Category: enhancement
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/last-commit-shared-walk` | `.worktrees/fix+last-commit-shared-walk` | — | polish (wave 9 review follow-ups) | M | Edge +0.1 |

## Problem

`ListEntriesWithLastCommit` (`internal/service/code_service_tree_last_commit.go:59`) calls `lastCommitTouching` once
per entry (line 194). Each call walks first-TREESAME parents from the head commit until the entry changes. An entry
untouched since the first commit, such as a `LICENSE`, walks the entire history alone.

Ticket 117 measured it on a 100k-commit fast-import repo with a 200-entry directory, 10 of them never touched after the
first commit: 134 s and 70.7 GB allocated on main (before #393 it was 304 s). Only the 60 s tree cache keeps the page
usable, so the first view of a large imported or mirrored repo after each push, or after the cache expires, hangs.

## Scope

- Resolve all of a directory's entries in one walk, without a separate walk per entry. Suggested shape:
  - Keep a frontier mapping each commit to the entries still pending at it.
  - At each commit, compare the directory's subtree hash with each parent's. When it matches a parent, every pending
    entry is TREESAME to that parent, so the whole set moves there without reading any entries.
  - Only when the subtree differs, compare the pending entries one by one.
  - At a merge, entries can follow different parents, which is why the frontier is keyed by commit.
  - An entry resolves at the first commit where it matches no parent, exactly as now.
- Keep `lastCommitTouching` for `LastCommitForPath` (one path), or route it through the same walk with one entry.
- Keep the semantics: `git log -1 -- <path>` for every entry, including across merges (ticket 99).
- Respect `ctx` and keep the cancellation behaviour.

## Acceptance criteria

- [x] A randomized equivalence test runs the old per-entry walk and the new shared walk on generated histories with
      merges, renames, deletions and re-additions, and they agree on every entry. The old walk is kept in the test as
      the oracle.
- [x] `code_service_tree_last_commit_merge_test.go` passes unchanged
- [x] On ticket 117's benchmark (100k commits, 200 entries, 10 untouched since the first commit), the listing is at
      least 10× faster than 134 s. Record the before and after numbers in the ticket's comments.
- [x] `docs/code-browser.md` describes the shared walk in one or two sentences

## Verification

`go test ./internal/service/ -run 'LastCommit|Tree'`, plus the throwaway benchmark from ticket 117 (not committed) run
on main and on the branch.

## Comments

2026-12-15 (wave 9 post-merge review): opened from ticket 117's benchmark (#398).

2026-12-15 (fix/last-commit-shared-walk): `lastCommitsInDir` (`code_service_tree_last_commit_walk.go`) resolves a whole
directory in one walk. The frontier is keyed by commit and popped newest committer time first. A parent with the same
directory hash takes every pending entry without a tree read; otherwise only that parent's directory is read and the
pending entries are compared once. `lastCommitTouching` stays for `LastCommitForPath`. The equivalence test runs 150
random histories (merges, deletions, re-additions, renames, shuffled commit times) against a copy of the old walk.

Ticket 117's benchmark again, one run each on an M5, fresh `CodeService` and repo opened per run:

| Build                             | Time   | Allocated | Allocs |
| --------------------------------- | ------ | --------- | ------ |
| main (`0649b563`, per-entry walk) | 97.6 s | 71.6 GB   | 838 M  |
| This branch (shared walk)         | 9.8 s  | 7.1 GB    | 83 M   |

10× on the same machine in the same session, and 13.7× against the 134 s in ticket 117. What remains is go-git reopening
the packfile for each of the three objects read per commit (commit, root tree, `wide/` tree), about 300k reads.
