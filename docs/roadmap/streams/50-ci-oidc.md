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

- A Job can ask for a short-lived, signed OIDC token. AWS, Google Cloud or Azure accepts the token for a sign-in. So
  nobody stores a cloud key in Cloudzilla.
- The instance publishes its OIDC discovery document and public keys. The cloud provider checks the signature with them.

## Read first

- `docs/ci.md` (The Workflow token, Environments, Security model)
- `docs/configuration.md`
- `docs/private-branches.md`
- [ADR 0013](../../adr/0013-the-workflow-token-acts-as-a-bot-with-a-closed-permission-table.md)

## Watch for

- This stream waits for 48, because the cloud providers' login steps are mostly Node actions.
- A cloud provider usually has to reach the instance over the internet to fetch the keys. Say so in the docs. Say also
  what an instance behind a firewall can do.
- A fork's Run never gets a token, not even an approved one. Any other Job gets one only when it asks with
  `id-token: write`. That name fails the parse today.
- The claims in the token decide who gets into a cloud account. Include the ids of the repository and its owner.
  Somebody else can take a name after a rename, transfer or deletion.
- The token names an environment only after that environment's rules have passed.
- The token goes to an outside service. To decide: what it says for a private branch, because it would carry the
  branch's name.
- Plan where the instance keeps the signing key. Plan also how an operator replaces it without breaking running Jobs.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-ci-oidc/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] In the same PR, this page deleted and its row in the [roadmap](../README.md) marked `done (#PR)`
