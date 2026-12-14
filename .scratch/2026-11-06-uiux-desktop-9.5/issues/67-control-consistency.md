# Consistent form markers, selection, menus and row chrome

Created: 2026-12-13
Category: enhancement
Status: done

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

- [x] Each item in Scope done
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Comments

2026-12-13 (wave 5 re-score): opened by ticket 22.

2026-12-13 (triage): ready-for-agent. Decisions:

- Required markers: `components.Label(forID, required, …)` already renders the red "*". Move the fork and import forms
  (and any form with its own grey "*") onto it.
- Selected rows: use the notifications' treatment (`bg-primary/5` family) for bulk-selected issue and PR rows too.
- Menus: the filter and bulk menus get a bottom scroll shadow past their max height, a filter input on any menu over
  8 items (Label included), and the bulk menus flip to stay inside the viewport.
- Copy: extract the inline Alpine copy from `repo.templ:668` into a `components.CopyButton` and use it on the conflict
  box's commands (`mergeability_box.templ:319`) and the other command blocks.
- Row chrome: drop the state badge on rows in a tab that already filters by that state; keep one Edit on an issue (the
  title's); Delete buttons use the outline destructive variant until the confirm dialog.

2026-12-13 (triage): all of 63–70 ship as one branch and one PR, `fix/uiux-polish-wave-6`, a commit per ticket in number order. `Blocked by` is that commit order.

2026-12-14 (implemented): Fork, import, new repository, new organization and new release labels all go through `components.Label` (one red "*"). Bulk-selected issue and PR rows use the notifications' `has-[:checked]:bg-ring/10`. The filter and bulk menus got a `scroll-shadow-b` bottom shadow, and the bulk menu measures itself and flips above its trigger or shifts to stay in the viewport; the filter inputs (over 8 items, Label included) already existed in both menus. `components.CopyButton` and `components.CopyBlock` replace the inline copy in `repo.templ` and `package_detail.templ`/`repo_toolbar.templ`, and add copy to the conflict box, the PR checkout menu and the packages how-to blocks. Issue and PR rows drop the state badge when the tab already filters to that state (`HideState`); account PR lists keep the Draft badge on the Open tab. The body's Edit button is gone: the title's Edit now opens the title and the description editors together (the title's Cancel closes both), each still saving on its own. There is no Delete button on issue pages, so the pink wash on those pages was the Close issue trigger, now the outline-destructive variant; the Delete row triggers in the invitations and IP allowlist cards use it too.
