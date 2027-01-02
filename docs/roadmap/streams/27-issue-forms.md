# 27. Issues: forms and moving

| Field      | Value                                                                   |
| ---------- | ----------------------------------------------------------------------- |
| Status     | `ready-for-agent`                                                       |
| Blocked by | [20](./20-issue-hierarchy.md), [21](./21-issue-planning-fields.md)      |
| Release    | v0.16.0                                                                 |
| Effort     | M                                                                       |
| Branch     | `feat/issue-forms`                                                      |
| Worktree   | `.worktrees/feat+issue-forms`                                           |
| PR title   | `feat(issues): YAML issue forms and moving issues between repositories` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Read YAML issue forms (`.github/ISSUE_TEMPLATE/*.yml`) and show them as a form with required fields.
- Move an issue to another repository.

## Read first

- `docs/code-browser.md` (issue and pull request templates)
- `docs/contributions.md`
- `docs/deleting.md`
- `docs/notifications.md`
- `docs/access-control.md` (private issues)

## Watch for

- 20 and 21 change the same issue pages, so this stream goes after both. If v0.16.0 gets too big, this is the first
  stream to move to a later release.
- A move needs rights in both repositories. It is a new create path, so it calls `ContributionService` in the target
  repository.
- A move must not make a private issue readable. The same holds for an issue that moves from a private repository to a
  public one. To decide: refuse such a move, or warn and ask.
- The old number keeps working as a link for people who can read the target repository. For anyone else, it must not
  reveal where the issue went.
- The target repository may lack the issue's labels, milestone, assignees or project cards. It may also lack its
  sub-issues (20) and planning fields (21). To decide: what happens to each.
- Add a new table that names an issue to `DeletionStore.Purge`.
- The JSON API takes an issue without a template today. To decide: whether a form's required fields apply there too.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-issue-forms/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] In the same PR, this page deleted and its row in the [roadmap](../README.md) marked `done (#PR)`
