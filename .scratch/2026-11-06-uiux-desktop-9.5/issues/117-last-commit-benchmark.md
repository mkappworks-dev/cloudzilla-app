# The last-commit walk has no large-repo benchmark

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-9-insights-followups` | `.worktrees/fix+wave-9-insights-followups` | — | polish (wave 9 review follow-ups) | S | — |

## Problem

Ticket 99 rewrote `lastCommitTouching` (`internal/service/code_service_tree_last_commit.go`). It now walks first
parents per entry and re-reads one tree path per commit, with no work shared between entries. On a wide directory
with a long history that is O(entries × commits) tree reads. The ticket asked for a benchmark if the walk's shape
changed, and it did, but #393 shipped without one. The 60s tree cache limits the impact.

There is also a run-on sentence in `docs/code-browser.md` (about line 61): "…is always listed fresh "Last commit" is
what `git log -1 …`".

## Scope

- Benchmark `ListEntriesWithLastCommit` on the 100k-commit fast-import repo, with a directory of about 200 entries.
  Compare the commit before #393 (a `git archive` export) with main.
- If main is more than 2× slower, share work between entries in one walk: resolve every pending entry per commit, and
  stop when none remain. Keep the merge semantics and the merge test.
- Fix the doc sentence.

## Acceptance criteria

- [ ] The before and after numbers are in the ticket's comments
- [ ] `code_service_tree_last_commit_merge_test.go` still passes
- [ ] The doc sentence reads correctly; `npm run fmt:check` passes

## Verification

The throwaway benchmark (not committed) and `go test ./internal/service/ -run LastCommit`.

## Comments

2026-12-15 (wave 9 post-merge review): opened from the read-only review of the merged wave 9 PRs.

