# 05. API versioning

| Field      | Value                                         |
| ---------- | --------------------------------------------- |
| Status     | `done`                                        |
| Blocked by | —                                             |
| Release    | v0.12.0                                       |
| Effort     | S                                             |
| Branch     | `tech/api-versioning`                         |
| Worktree   | `.worktrees/tech+api-versioning`              |
| PR title   | `tech(api): serve the JSON API under /api/v1` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Serve every JSON route under `/api/v1`; keep the unversioned paths as aliases until 1.0, then decide.
- Write the compatibility rule (additive changes only within a version) and the deprecation policy for API fields,
  config keys and Workflow keys as an ADR.
- Point `cz` and the docs at `/api/v1`.

## Read first

- `docs/api-reference.md`
- `docs/cli.md`
- `docs/ci.md` (runner API)
- `docs/adr/`

## Watch for

- Cheapest now, while no outside client exists; every later stream adds routes under the new prefix.
- The runner API and the registry's `/v2` are their own protocols: leave their paths alone. Moving the runner's would
  break every installed `cz-runner`.

## Acceptance criteria

- [x] A spec at `.scratch/<date>-api-versioning/spec.md` with its tickets, its open questions answered
- [x] Every ticket of that spec `done`, in one PR from the branch above
- [x] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [x] Status set to `done` in this file
