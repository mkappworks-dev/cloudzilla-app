# 48. CI: GitHub Actions support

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

- Goes first in v0.17.0: many scanners whose results 25 shows are distributed as Actions.
- It runs more third-party code. ADR 0015 stays in force: the Job is the boundary, the server resolves, and other
  owners' actions need a full commit SHA. Its "Composite only" point needs an update in the same PR.
- `pull_request_target` stays out, as the [roadmap](../README.md#releases-and-streams) says. Container actions stay out
  too.
- To decide: where `node` comes from, since a Job's image may not have it, and which versions. Pre and post hooks need
  an answer too.
- To decide: which of GitHub's tool, cache and artifact services to offer. Many Node actions call them and fail without
  them.
- `GITHUB_ENV` lets one Step change the environment of the next ones. Name the variables that it can't set.
- A summary is Markdown from a Job. Sanitise it, mask secrets in it, limit its size, and show it only to those who can
  see the Run.
- A failure that `continue-on-error` lets through must still be visible. Say what it does to required checks.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-actions-compat/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] In the same PR, this page deleted and its row in the [roadmap](../README.md) marked `done (#PR)`
