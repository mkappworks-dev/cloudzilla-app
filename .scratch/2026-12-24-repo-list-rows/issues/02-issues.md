# Issue list lines up in columns

Created: 2026-12-24
Category: enhancement
Status: ready-for-agent
Blocked by: 01

Spec: [../spec.md](../spec.md). Mocks: `issues.html`, `issues_closed.html`, `issues_filtered.html`.

## What to build

Extend `AccountIssueHead` and `AccountIssueRow` as ticket 01 did for pull requests, and use them in `pages/issues.templ` in place of `IssueListRow`, which stays for Search without its bulk fields. `PageIssues` already loads the repository's milestones, so match them by `MilestoneID` instead of adding a query. Once both lists pass headings, drop the bar without them from `BulkSelectHead`.

The milestone column is 230px here, so the due date fits beside the name.

## Acceptance criteria

- [ ] Priority, milestone and due date show in columns, with a due date that is near in amber
- [ ] A closed issue shows its close date and reason ("Completed" or "Not planned"), and no due date
- [ ] A private issue keeps its lock, and stays hidden from those who cannot see it
- [ ] Pinned issues do not change
- [ ] Bulk select and shortcuts work as before, and a reader sees headings and no checkboxes
- [ ] `/issues` and Search look the same as before
- [ ] Matches its mocks in light and dark at 1440, 820 and 390, with no sideways scroll
