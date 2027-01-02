# 28. CI: GitHub Actions support

| Field      | Value                                                                      |
| ---------- | -------------------------------------------------------------------------- |
| Status     | `ready-for-agent`                                                          |
| Blocked by | —                                                                          |
| Release    | v0.17.0                                                                    |
| Effort     | L                                                                          |
| Branch     | `feat/actions-compat`                                                      |
| Worktree   | `.worktrees/feat+actions-compat`                                           |
| PR title   | `feat(ci): Node actions, GITHUB_ENV, step summaries and continue-on-error` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Run Node actions (`using: node20` and later), beside composite ones.
- `GITHUB_ENV`, `GITHUB_STEP_SUMMARY` and `continue-on-error`.

## Read first

- `docs/ci.md` (Actions, Not supported, Security model)
- [ADR 0015](../../adr/0015-actions-are-resolved-by-the-server-and-the-job-is-the-boundary.md)
- [ADR 0004](../../adr/0004-workflow-format-is-a-github-actions-subset.md)
- [ADR 0003](../../adr/0003-workflow-code-runs-only-on-runners-in-containers.md)

## Watch for

- This stream goes first in v0.17.0. Many scanners whose results 29 shows are distributed as Actions.
- Jobs will run more third-party code. ADR 0015 still applies: the Job is the boundary, and the server resolves Actions.
  An Action of another owner needs a full commit SHA. Update the ADR's "Composite only" point in the same PR.
- `pull_request_target` is not part of this stream, as the [roadmap](../README.md#releases-and-streams) says. Container
  actions are not either.
- To decide: where `node` comes from, since a Job's image may not have it. Say which versions to support, and whether
  pre and post hooks run.
- To decide: which of GitHub's tool, cache and artifact services to offer. Many Node actions call them and fail without
  them.
- `GITHUB_ENV` lets one Step change the environment of the next ones. Name the variables that it can't set.
- A step summary is Markdown from a Job. Sanitise it, mask secrets in it and limit its size. Show it only to people who
  can see the Run.
- When `continue-on-error` lets a failure through, the Run must still show it. Say what it does to required checks.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-actions-compat/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] In the same PR, this page deleted and its row in the [roadmap](../README.md) marked `done (#PR)`
