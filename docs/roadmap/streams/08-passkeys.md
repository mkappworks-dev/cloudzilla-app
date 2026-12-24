# 08. Identity: passkeys

| Field      | Value                                                                  |
| ---------- | ---------------------------------------------------------------------- |
| Status     | `ready-for-agent`                                                      |
| Blocked by | —                                                                      |
| Release    | v0.13.0                                                                |
| Effort     | L                                                                      |
| Branch     | `feat/passkeys`                                                        |
| Worktree   | `.worktrees/feat+passkeys`                                             |
| PR title   | `feat(auth): passkeys as a second factor and for passwordless sign-in` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- WebAuthn passkeys as a second factor beside TOTP, and as a passwordless sign-in.
- Manage passkeys in settings; admins can reset them like TOTP.

## Read first

- `docs/access-control.md`
- `docs/sso.md`
- `docs/configuration.md`

## Watch for

- The relying-party ID comes from `base_url`: a wrong one locks everyone out.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-passkeys/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
