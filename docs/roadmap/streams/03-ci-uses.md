# 03. CI: reusable actions and workflows

| Field      | Value                                               |
| ---------- | --------------------------------------------------- |
| Status     | `ready-for-agent`                                   |
| Blocked by | —                                                   |
| Release    | v0.11.0                                             |
| Effort     | L                                                   |
| Branch     | `feat/ci-uses`                                      |
| Worktree   | `.worktrees/feat+ci-uses`                           |
| PR title   | `feat(ci): uses for actions and reusable workflows` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- `uses:` on a Step: actions from a repository on this instance, and from an allowlisted outside source.
- `uses:` on a Job: reusable workflows (`workflow_call`) with inputs, secrets and outputs.

## Read first

- `docs/ci.md`
- `docs/adr/0003-workflow-code-runs-only-on-runners-in-containers.md`
- `docs/adr/0004-workflow-format-is-a-github-actions-subset.md`
- `docs/repo-import.md` (SSRF guard)

## Watch for

- Fetching and running third-party code changes the security model: needs a grilling pass and an ADR update before the
  spec.
- Edits the runner and the job spec, as 04 does. 04 merges first, while the security questions here are settled.
- Decide which action runtimes run (container, composite, Node) and where fetched actions are cached and pinned.

## Acceptance criteria

- [x] A spec at `.scratch/<date>-ci-uses/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
