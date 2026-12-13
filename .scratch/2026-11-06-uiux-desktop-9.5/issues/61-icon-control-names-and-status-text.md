# Names for icon-only controls and status text for CI icons

Created: 2026-12-12
Category: enhancement
Status: done
Blocked by: 55, 56

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-5` | `.worktrees/fix+uiux-polish-wave-5` | — | polish (wave 4 findings) | M | A11y +0.4 |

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

- [x] Each item in Scope done (the VoiceOver pass moved to ticket 62)
- [x] `tests/a11y/allowlist.js` entries for the routes this ticket names are removed (the `.-ml-1` `label-content-name-mismatch` first, then `color-contrast`); any entry left has a one-line reason, and the gate fails if the list grows
- [x] A component test checks `status_icon`, `run_status_icon` and `ci_badge` for text, and `LabelChip` for 4.5:1 across a spread of label colours in both themes
- [x] Routes the gate lacks (`repo-checks`, the Actions run page, the filter menus) are added to `routes.js`
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-12 (wave 4 re-score): opened by ticket 22.

2026-12-13 (triage): ready-for-agent. Decisions:

- Fold into ticket 12's axe gate. It already scans every desktop route in light and dark, and `button-name` and
  `link-name` are serious, so an unnamed icon button already fails unless `allowlist.js` records it. The real work is
  burning that list down (it was left to ticket 22 and never was) and covering what axe can't: CI icons that carry
  meaning by colour, and `LabelChip` contrast.
- The VoiceOver pass stays manual, recorded in the PR.
- Not CI. The gate runs locally (`docs/testing.md`); Chromium plus a seeded server in CI is its own piece of work.
- `Blocked by: 55, 56`: it audits the final markup of the menus and split buttons they change. If the burn-down alone
  passes about 40 entries, split the VoiceOver and chip items into a follow-up ticket.

2026-12-13 (triage): all of 53–61 ship as one branch and one PR, `fix/uiux-polish-wave-5`, a commit per ticket in the order 53, 54, 55, 56, 57, 58, 59, 60, 61. `Blocked by` is that commit order. 60 stays its own commit so the vendored bundle can be reverted alone.

2026-12-13 (maintainer): done. The automated scope is complete (allowlist 308 → 8 entries, CI status text, label chip
contrast, new gate routes); the manual VoiceOver pass moved to ticket 62 (`ready-for-human`).
