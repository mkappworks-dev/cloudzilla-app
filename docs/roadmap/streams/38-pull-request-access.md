# 38. Who can contribute

| Field      | Value                                                                       |
| ---------- | --------------------------------------------------------------------------- |
| Status     | `needs-triage`                                                              |
| Blocked by | 13                                                                          |
| Release    | v0.14.0                                                                     |
| Effort     | L                                                                           |
| Branch     | `feat/pull-request-access`                                                  |
| Worktree   | `.worktrees/feat+pull-request-access`                                       |
| PR title   | `feat(access): choose who can contribute, and ban people from a repository` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Who can open pull requests, open issues, start discussions, and comment: everyone who can read, people with write
  access and approved contributors, or people with write access.
- One list of approved contributors per repository, of accounts and teams, that gives no push access.
- Bans of single accounts from one repository.

## Read first

- `docs/access-control.md`
- `docs/private-branches.md`
- `docs/settings-file.md`
- `docs/notifications.md`

## Watch for

- The check belongs in the service layer, on every path that creates something.
- A refusal must not reveal a private branch or a hidden pull request.
- A ban must hold in the SQL forms of the role checks too, not only in `RepoService`.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-pull-request-access/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
