# 49. Later: symbols in the main search

| Field      | Value                                                        |
| ---------- | ------------------------------------------------------------ |
| Status     | `needs-triage`                                               |
| Blocked by | 41, done (#529)                                              |
| Release    | Later                                                        |
| Effort     | M                                                            |
| Branch     | `feat/main-symbol-search`                                    |
| Worktree   | `.worktrees/feat+main-symbol-search`                         |
| PR title   | `feat(search): find functions and types across repositories` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Type part of a name in the main search and find the functions and types that match in every repository the viewer can
  read, on each default branch.

## Read first

- `docs/code-navigation.md`
- `docs/private-branches.md`
- The spec of 41, in git history: `git show 2416c40b:.scratch/2026-12-28-symbol-search/spec.md`

## Watch for

- Left out of 41 because only repositories somebody looked a name up in have been read. This needs every default branch
  read in the background, which changes stream 14's decision that nothing is read on a push.
- Space for each repository: code navigation's data was 13 MB for Cloudzilla, 36 MB for Kubernetes and 392 MB for 50,000
  Linux files, before 41's names.
- Stored rows don't say which branch holds a file. Only files on a default branch may appear, and nothing may hint at a
  private branch.
- 41 searches one repository without an index on the names. Many repositories at once will need one.
- To decide: when the reading runs, how results from many repositories are ranked and limited, a Symbols tab or
  suggestions in the search box, and the rate limit.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-main-symbol-search/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
