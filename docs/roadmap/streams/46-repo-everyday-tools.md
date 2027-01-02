# 46. Repositories: everyday tools

| Field      | Value                                                                     |
| ---------- | ------------------------------------------------------------------------- |
| Status     | `ready-for-agent`                                                         |
| Blocked by | —                                                                         |
| Release    | v0.16.0                                                                   |
| Effort     | M                                                                         |
| Branch     | `feat/repo-everyday-tools`                                                |
| Worktree   | `.worktrees/feat+repo-everyday-tools`                                     |
| PR title   | `feat(repos): rename branches, generate release notes and show CI badges` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Rename a branch, the default one included.
- Generate release notes from the pull requests merged since the last release.
- A status badge image for a Workflow, to put in a README.

## Read first

- `docs/code-browser.md` (branches and tags)
- `docs/pr-merge.md` and `docs/stacked-prs.md`
- `docs/private-branches.md`
- `docs/repo-rules.md`
- `docs/ci.md`

## Watch for

- A rename must update everything that names the branch. That covers open pull requests from and into it, those from
  forks too, and Stacks. It also covers branch rules, Invite lists, auto-merge and the merge queue (17).
- To decide: what happens to a branch rule whose pattern no longer matches. Nobody may use a rename to avoid a rule.
- To decide: what happens to Workflow filters and environments that name the old branch.
- To decide: whether the old name's links and fetches lead to the new one, and for how long.
- Every reader sees the generated notes. They must not name a pull request that is hidden on a private branch. Use
  `PublicView`.
- A badge must not reveal the state of a private repository or a private branch. It answers as if the repository or
  branch didn't exist.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-repo-everyday-tools/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] In the same PR, this page deleted and its row in the [roadmap](../README.md) marked `done (#PR)`
