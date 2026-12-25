# 29. Packages: Maven, Cargo, NuGet and Helm

| Field      | Value                                                     |
| ---------- | --------------------------------------------------------- |
| Status     | `ready-for-agent`                                         |
| Blocked by | [28](./28-registry-npm-pypi.md)                           |
| Release    | v0.18.0                                                   |
| Effort     | L                                                         |
| Branch     | `feat/registry-jvm-rust-dotnet`                           |
| Worktree   | `.worktrees/feat+registry-jvm-rust-dotnet`                |
| PR title   | `feat(packages): Maven, Cargo, NuGet and Helm registries` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Maven, Cargo (sparse index), NuGet and Helm registries on 28's shared model.

## Read first

- `docs/package-registry.md`

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-registry-jvm-rust-dotnet/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
