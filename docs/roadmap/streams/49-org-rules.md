# 49. Organizations: shared rules and limited tokens

| Field      | Value                                                                                     |
| ---------- | ----------------------------------------------------------------------------------------- |
| Status     | `ready-for-agent`                                                                         |
| Blocked by | —                                                                                         |
| Release    | v0.17.0                                                                                   |
| Effort     | L                                                                                         |
| Branch     | `feat/org-rules`                                                                          |
| Worktree   | `.worktrees/feat+org-rules`                                                               |
| PR title   | `feat(orgs): organization-wide branch and push rules, and tokens limited to repositories` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Branch rules and push rules set once for every repository of an organization.
- Personal access tokens limited to chosen repositories.

## Read first

- `docs/repo-rules.md`
- `docs/pr-merge.md` (branch rules)
- `docs/organizations.md`
- `docs/access-control.md` (token scopes and targets)
- `docs/api-reference.md` (Signed requests)
- `docs/settings-file.md`

## Watch for

- Organization rules combine with a repository's own. To decide: which wins, and whether a repository can be stricter,
  looser or exempt. The instance's required secret scanning modes are a precedent.
- To decide: whether tag rules come too, and who may bypass an organization rule.
- Rules run on every path that moves a ref, listed in `docs/repo-rules.md`. An organization rule must hold on all of
  them, and the check fails closed.
- A repository's settings show the organization's rules that apply to it. A transfer changes them.
- Only `repo:admin` tokens can be given targets today, and a target must be something their creator administers. A
  limited token needs only the access that its owner has.
- `middleware.TargetAllows` checks routes that name a repository or organization. Decide what a limited token gets from
  the others, such as search, lists and notifications, so that they don't reveal more.
- Existing tokens keep working unchanged.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-org-rules/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] In the same PR, this page deleted and its row in the [roadmap](../README.md) marked `done (#PR)`
