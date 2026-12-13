# Contrast on label chips, disabled buttons and small badges

Created: 2026-12-13
Category: enhancement
Status: needs-triage

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-6` | `.worktrees/fix+uiux-polish-wave-6` | — | polish (wave 5 findings) | M | A11y +0.3, Dark +0.1 |

## Problem

Accessibility is still the lowest dimension (Claude 7.75, Codex 8.75). What the wave 5 shots show:

1. Pale label colours: the cyan "enhancement" dot in the label menu and its chip on white (light); the teal "help
   wanted" chip on a selected grey row (dark) (`pulls-filter-menu`, `issues-filter-menu`, `issues-bulk-select`).
2. Disabled primary buttons are plain grey with low-contrast text, and the reason sits in a paragraph away from the
   button (`pull-new-empty-compare`, `org-new`).
3. The slash-circle run status (skipped or cancelled) is unclear at a glance; ticket 61 gave the icons sr-only text, but
   sighted users get no label (`repo-checks`, `actions`, `repo-tree`).
4. Ruby and Python language badges on gists are thin purple on the dark list (`gists`).

Shot names refer to the wave 5 capture (spec.md, Comments, 2026-12-13).

## Scope

- `LabelChip` and the label menu dot keep 4.5:1 for text and 3:1 for the dot against both the row and its selected
  state, in both themes; ticket 61's contrast test covers the selected row.
- Disabled primary buttons meet 3:1 against their surface and carry the reason (`aria-describedby` and a tooltip).
- Cancelled and skipped statuses show a visible word on hover and in list rows where space allows.
- Language badges use the same weight as the neutral ones.

## Acceptance criteria

- [ ] Each item in Scope done
- [ ] The axe gate stays green; any new allowlist entry has a reason
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Comments

2026-12-13 (wave 5 re-score): opened by ticket 22.
