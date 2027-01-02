# 50. CI: sign-in to cloud providers

| Field      | Value                                                                 |
| ---------- | --------------------------------------------------------------------- |
| Status     | `ready-for-agent`                                                     |
| Blocked by | [48](./48-actions-compat.md)                                          |
| Release    | v0.18.0                                                               |
| Effort     | M                                                                     |
| Branch     | `feat/ci-oidc`                                                        |
| Worktree   | `.worktrees/feat+ci-oidc`                                             |
| PR title   | `feat(ci): short-lived OIDC tokens for signing in to cloud providers` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- A Job can ask for a short-lived signed OIDC token, which AWS, Google Cloud or Azure accepts for a sign-in. No cloud
  key is stored in Cloudzilla.
- The instance publishes the OIDC discovery document and the public keys that the provider checks the signature with.

## Read first

- `docs/ci.md` (The Workflow token, Environments, Security model)
- `docs/configuration.md`
- `docs/private-branches.md`
- [ADR 0013](../../adr/0013-the-workflow-token-acts-as-a-bot-with-a-closed-permission-table.md)

## Watch for

- Waits for 48, because the providers' login steps are mostly Node actions.
- A provider usually has to reach the instance over the internet to fetch the keys. Say so in the docs, and what an
  instance behind a firewall can do.
- A fork's Run never gets a token, not even an approved one. Any other Job gets one only when it asks with
  `id-token: write`, a name that fails the parse today.
- The claims decide who gets into a cloud account. Include the ids of the repository and its owner, because a name can
  be taken over after a rename, transfer or deletion.
- An environment's claim appears only once its rules have passed.
- The token goes to an outside service. To decide: what it says for a private branch, whose name it would carry.
- Plan where the signing key is kept and how it is replaced without breaking running Jobs.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-ci-oidc/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] In the same PR, this page deleted and its row in the [roadmap](../README.md) marked `done (#PR)`
