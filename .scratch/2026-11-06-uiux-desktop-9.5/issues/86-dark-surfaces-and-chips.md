# Dark mode: surface steps, scrims, chips and disabled controls

Created: 2026-12-14
Category: enhancement
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/controls-and-dark-surfaces` | `.worktrees/fix+controls-and-dark-surfaces` | — | polish (wave 7 findings) | M | Dark +0.2, A11y +0.1 |

## Problem

1. The dark page is pure black with panels a step lighter and 1px borders; dialog scrims are near-opaque black so a dialog separates only by its border (`issue-close-dialog`, `admin-user-make-superadmin-dialog`, `admin-mode-identity-error`; Claude).
2. Project cards blend into their columns (`project-board`; Codex). Some chips (help wanted teal, dark-red bug and Ruby) are low contrast on dark (`issues-label-menu`, `project-detail-board`, `profile`; both).
3. Disabled controls look enabled, and the read-only username is indistinguishable from editable fields (`org-settings-selects`, `account-settings`; both). A selected reaction differs only by a faint background (`issue`; Codex).

Shot names refer to the wave 7 capture (spec.md, Comments, 2026-12-14).

## Scope

- Lift the dark card and column surfaces one step and use a translucent grey scrim.
- Tune chip foreground and background pairs for 4.5:1 per colour, in both themes.
- A distinct disabled style and a read-only field style; a border or check on a selected reaction.

## Acceptance criteria

- [x] Each item in Scope done
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 7 re-score): opened by ticket 22.

2026-12-14 (implemented): dialog scrims use a new `--scrim` token (translucent grey in dark, near-black in light) via `backdrop:bg-scrim`. Dark project cards sit on `bg-secondary` above the column. Label chips keep the computed 4.5:1 pairs (the existing tests still pass); the dark tint and border alphas rose (0x2e to 0x38, 0x66 to 0x8c) so the chip reads as a shape on black. Disabled buttons are muted with a dashed border and no opacity fade; disabled and read-only inputs, selects and textareas get the same muted fill and dashed border from one unlayered rule in `tailwind/input.css`. A selected reaction gets a solid primary border and ring plus `aria-pressed`. The org Rename button now explains itself ("Change the slug to enable Rename.").
