# 11. Identity: SCIM and SAML group mapping

| Field      | Value                                                 |
| ---------- | ----------------------------------------------------- |
| Status     | `ready-for-agent`                                     |
| Blocked by | —                                                     |
| Release    | v0.13.0                                               |
| Effort     | M–L                                                   |
| Branch     | `feat/sso-provisioning`                               |
| Worktree   | `.worktrees/feat+sso-provisioning`                    |
| PR title   | `feat(sso): SCIM provisioning and SAML group mapping` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- SCIM 2.0 users and groups: create, suspend and map to teams.
- SAML group mapping to organisations and teams, like the LDAP mapping.

## Read first

- `docs/sso.md`
- `docs/organizations.md`
- `docs/access-control.md`

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-sso-provisioning/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
