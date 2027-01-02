# 44. Security: code quality

| Field      | Value                                                          |
| ---------- | -------------------------------------------------------------- |
| Status     | `needs-triage`                                                 |
| Blocked by | [25](./25-code-scanning.md)                                    |
| Release    | v0.17.0                                                        |
| Effort     | M                                                              |
| Branch     | `feat/code-quality`                                            |
| Worktree   | `.worktrees/feat+code-quality`                                 |
| PR title   | `feat(ci): test coverage and quality results on pull requests` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Upload test coverage and quality results from a CI Job; show them per repository and on pull requests.
- The maintainer decides how much of this to build before the spec is final. See "To decide".

## To decide

- **Coverage only, or quality too.** Coverage is a percentage and the lines that tests miss. Quality adds ratings and
  maintainability.
- **Whether it stays in v0.17.0.** It waits for 25. If it would delay v0.17.0, it can move to a later release.

## Read first

- The spec and code of 25, for the upload and alerts this can reuse
- `docs/ci.md`
- `docs/pr-merge.md`
- `docs/private-branches.md`

## Watch for

- Reuse 25's upload and alerts where they fit. SARIF carries findings, not coverage, so coverage needs a format of its
  own.
- Cloudzilla shows results that a tool in CI computed. It doesn't analyse code itself.
- Only people who see a private branch see the results of its Runs. The repository's own numbers come from the default
  branch only.
- The Workflow token of a fork's Run only reads. To decide: how a pull request from a fork gets results.

## Acceptance criteria

- [ ] The maintainer's answers to "To decide" recorded in the spec
- [ ] A spec at `.scratch/<date>-code-quality/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] In the same PR, this page deleted and its row in the [roadmap](../README.md) marked `done (#PR)`
