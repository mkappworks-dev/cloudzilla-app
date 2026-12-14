# Copy feedback, the reauth error and small hint text

Created: 2026-12-14
Category: bug
Status: needs-triage

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-7` | `.worktrees/fix+uiux-polish-wave-7` | — | polish (wave 6 findings) | S | A11y +0.1, Content +0.1 |

## Problem

Small feedback gaps (wave 6, Claude):

1. `components.CopyButton` swaps its icon to a check for 1.5s but announces nothing: no live region or label
   change, so a screen reader user gets no "Copied" (`pull-conflicts-copied-viewport`).
2. A wrong password always says "Your password or two-factor code was incorrect" (`settings_helpers.go:45`, `:97`),
   even in a dialog that only asked for a password (`admin-mode-identity-error`).
3. The admin mode page says "for a limited time"; the duration (one hour) appears only in the banner afterwards
   (`admin_mode.templ:19`; `admin-mode-page`).
4. The command palette footer hints are 10–11px muted text (`layout/palette.templ:69`, `:72`), as is the Author
   menu's explanation (`command-palette`, `account-issues-author-menu`).

Shot names refer to the wave 6 capture (spec.md, Comments, 2026-12-14).

## Scope

- CopyButton updates an `aria-live` status (or its label) to "Copied".
- The reauth error names what was asked: password, code, or both.
- The admin mode page states the session length.
- Palette and menu hints at 12px and 4.5:1.

## Acceptance criteria

- [ ] Each item in Scope done
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 6 re-score): opened by ticket 22.
