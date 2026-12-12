# Bulk actions toolbar

Created: 2026-12-12
Category: enhancement
Status: ready-for-agent
Blocked by: —

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-5` | `.worktrees/fix+uiux-polish-wave-5` | — | polish (wave 4 findings) | M | Interaction +0.2 |

## Problem

The issue and pull request bulk toolbar (#371) packs Close, a label select with Add and Remove, an unlabelled
username field with Assign and Unassign, and a milestone select into one row of equal buttons, and the header checkbox
stays unchecked rather than indeterminate with two rows selected (wave 4, Claude, `issues-bulk-select`).

Shot names refer to the wave 4 capture (spec.md, Comments, 2026-12-12).

## Scope

- Close stays a visible button; Label, Assignee and Milestone become menus like the filter bar's, the assignee menu
  with a type-to-filter list of people instead of a free username field.
- The header checkbox is indeterminate when some rows are selected and says how many in its accessible name.

## Files

- `pages/issues.templ`, `pages/pulls.templ` bulk bar, `static/` bulk selection script; mocks `issues.html`, `pulls.html`

## Acceptance criteria

- [ ] Each item in Scope done
- [ ] Label and Assignee menus are tri-state (all, some or none of the selection) and submit at once; Milestone is a single-choice menu with "No milestone"
- [ ] No change to `BulkService` or its action names
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-12 (wave 4 re-score): opened by ticket 22.

2026-12-13 (triage): ready-for-agent. Decisions:

- The bar (`components/bulk_select.templ`) is a POST form whose buttons carry `name=action`; the server takes
  `add_label`, `remove_label`, `assign`, `unassign`, `milestone`. Keep that contract.
- Label and Assignee become tri-state menus: a row checked for all, some or none of the selection. Clicking a row
  removes it if all or some of the selection has it, otherwise adds it, submitting `add_*` or `remove_*` at once, with
  no Apply button. Assignee has a type-to-filter list from the source `#bulk-people` uses today (repository
  collaborators). Milestone is a single choice.
- Header checkbox: `indeterminate` when some rows are selected, accessible name "Select all issues on this page (2 of
  25 selected)".
- Independent of 53–55. `pulls.templ` is shared with 55, but the edits are in different regions (bulk bar versus list
  row).

2026-12-13 (triage): all of 53–61 ship as one branch and one PR, `fix/uiux-polish-wave-5`, a commit per ticket in the order 53, 54, 55, 56, 57, 58, 59, 60, 61. `Blocked by` is that commit order. 60 stays its own commit so the vendored bundle can be reverted alone.
