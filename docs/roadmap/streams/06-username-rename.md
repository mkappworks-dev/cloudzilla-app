# 06. Identity: username rename

| Field      | Value                                           |
| ---------- | ----------------------------------------------- |
| Status     | `ready-for-agent`                               |
| Blocked by | —                                               |
| Release    | v0.13.0                                         |
| Effort     | L                                               |
| Branch     | `feat/username-rename`                          |
| Worktree   | `.worktrees/feat+username-rename`               |
| PR title   | `feat(users): rename a username with redirects` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Rename a username; old URLs, git remotes and API paths redirect.
- The old name is held for a while before anyone else can take it.

## Read first

- `docs/repo-rename.md` (`repo_aliases`)
- `docs/organizations.md` (`org_aliases`)
- `docs/package-registry.md`

## Watch for

- Follow the alias pattern repos and orgs already use.
- Container image names include the owner: decide what happens to `docker pull` of the old name.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-username-rename/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
