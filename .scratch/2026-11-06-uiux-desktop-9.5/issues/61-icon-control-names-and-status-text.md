# Names for icon-only controls and status text for CI icons

Created: 2026-12-12
Category: enhancement
Status: needs-triage
Blocked by: —

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/icon-control-names` | `.worktrees/fix+icon-control-names` | — | polish (wave 4 findings) | M | A11y +0.4 |

## Problem

Accessibility is still the lowest dimension (Claude 7.75). Besides the focus ring fixed in the wave 4 polish, the
reviewer could not confirm names for icon-only controls (sidebar edit pencils, copy and code buttons, trash icons,
avatar-only reviewers) and found CI status shown by icon colour alone (`repo-checks`, `actions`, `repo-tree`), and pale
label chips for light label colours in light mode (`issues-filter-menu`, `pulls-filter-menu`).

Shot names refer to the wave 4 capture (spec.md, Comments, 2026-12-12).

## Scope

- Every icon-only button and link on the routes in `tests/a11y/routes.js` has an accessible name; the axe gate covers
  the pages named above.
- CI status icons carry visible or sr-only text (Passed, Failed, Cancelled, Running).
- Label chips meet 4.5:1 text contrast in light and dark for any label colour (check `LabelChip`'s contrast pick).
- A screen-reader pass (VoiceOver) over repo home, a pull request and the Actions run page, recorded in the PR.

## Files

- `tests/a11y/`, `components/label_chip.templ`, CI status components, sidebars with edit pencils

## Acceptance criteria

- [ ] Each item in Scope done
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-12 (wave 4 re-score): opened by ticket 22.
