# Consistent form markers, selection, menus and row chrome

Created: 2026-12-13
Category: enhancement
Status: needs-triage

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-6` | `.worktrees/fix+uiux-polish-wave-6` | — | polish (wave 5 findings) | M | Visual +0.2, Interaction +0.2 |

## Problem

Small inconsistencies Claude listed in wave 5:

1. Required-field markers: a grey "*" on fork and import, a red "*" on new repository, none on settings forms
   (`repo-fork`, `repo-import`, `org-new`, `repo-new`).
2. Selected rows: a grey wash on bulk-selected issues, a blue tint on selected notifications (`issues-bulk-select`,
   `notifications-selected`).
3. Menus clip long lists at about 8 rows with no scroll hint; the Label menu has no filter while Author and Assignee do;
   the bulk Assignee menu sits flush against the viewport edge (`issues-filter-menu`, `issues-bulk-assignee-menu`).
4. The conflict box's git commands have no copy button, unlike push instructions and package install
   (`pull-conflicts`).
5. Row chrome: an "Open" badge on every row of the Open tab, two Edit buttons on an issue (title and body), pink Delete
   buttons as loud as primary actions (`issues`, `account-issues`, `issue-detail`).

Shot names refer to the wave 5 capture (spec.md, Comments, 2026-12-13).

## Scope

- One required-field marker, applied by the shared field component.
- One selected-row treatment for lists with checkboxes.
- Menus: a scroll shadow past the max height, a filter on any menu over 8 items, kept inside the viewport.
- Copy buttons on every command block, through the existing copy component.
- State badges hidden where the tab already filters by that state; one Edit per issue; Delete as an outline danger
  button until confirmed.

## Acceptance criteria

- [ ] Each item in Scope done
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Comments

2026-12-13 (wave 5 re-score): opened by ticket 22.
