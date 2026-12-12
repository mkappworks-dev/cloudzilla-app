# Bulk actions toolbar

Created: 2026-12-12
Category: enhancement
Status: needs-triage
Blocked by: —

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/bulk-actions-toolbar` | `.worktrees/fix+bulk-actions-toolbar` | — | polish (wave 4 findings) | M | Interaction +0.2 |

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
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-12 (wave 4 re-score): opened by ticket 22.
