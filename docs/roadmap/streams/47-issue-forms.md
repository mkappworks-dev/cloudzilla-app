# 47. Issues: forms and moving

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

- 20 and 21 change the same issue pages, so this goes after both. It is the first stream to move to a later release if
  v0.16.0 gets too big.
- A move needs rights in both repositories. It is a new create path, so it calls `ContributionService` in the target.
- A private issue must not become readable by moving it, nor an issue of a private repository by moving it to a public
  one. To decide: refuse, or warn and ask.
- The old number keeps working as a link for people who can read the target. For anyone else it must not reveal where
  the issue went.
- To decide: what happens to labels, milestones, assignees, project cards, sub-issues (20) and planning fields (21) that
  the target doesn't have.
- A new table that names an issue goes into `DeletionStore.Purge`.
- The JSON API takes an issue without a template today. To decide: whether a form's required fields hold there too.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-issue-forms/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] In the same PR, this page deleted and its row in the [roadmap](../README.md) marked `done (#PR)`
