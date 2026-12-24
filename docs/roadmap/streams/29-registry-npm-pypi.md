# 29. Packages: npm, PyPI and retention

| Field      | Value                                                             |
| ---------- | ----------------------------------------------------------------- |
| Status     | `ready-for-agent`                                                 |
| Blocked by | —                                                                 |
| Release    | v0.23.0                                                           |
| Effort     | L                                                                 |
| Branch     | `feat/registry-npm-pypi`                                          |
| Worktree   | `.worktrees/feat+registry-npm-pypi`                               |
| PR title   | `feat(packages): npm and PyPI registries with retention policies` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- npm and PyPI registries with the same token scopes as the OCI registry.
- Retention policies (keep N versions, delete untagged after N days) for every package type.

## Read first

- `docs/package-registry.md`
- `docs/storage.md`
- `docs/cli.md` (token scopes)

## Watch for

- Retention runs through the existing GC; do not add a second sweeper.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-registry-npm-pypi/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
