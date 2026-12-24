# Workflow runs line up in columns

Created: 2026-12-24
Category: enhancement
Status: ready-for-agent

Spec: [../spec.md](../spec.md). Mock: `actions.html` (its "Mock state" bar switches states and roles).

## What to build

Rebuild `actionsRunRow` in `pages/actions.templ` with columns for branch, duration and started. The commit stays under the title. Approve stays beside the title it belongs to. `actionsStatuses` does not change.

## Acceptance criteria

- [ ] Branch, duration and start time line up, and a long branch is cut with its full name in a tooltip
- [ ] A run with no duration yet shows a dash, and phones leave it out
- [ ] Approve shows only to someone who can approve, and still works
- [ ] The Invalid workflow and Approval required badges and the "No runner with label" note still show
- [ ] The pull request and commit links open their own pages, not the run
- [ ] Matches its mock in light and dark at 1440, 820 and 390, with no sideways scroll
