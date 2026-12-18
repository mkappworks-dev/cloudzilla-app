# Unchecked radios render as filled grey discs in dark

Created: 2026-12-18
Category: bug
Status: done

From the wave 11 re-score (audit.md, "Wave 11 re-score", the list for the next wave): `w11-issue-close-reason-menu`,
the filter menus and `w11-upload-files` in dark.

## Problem

Radios and checkboxes are native controls tinted with `accent-color`. Under `color-scheme: dark` Chromium paints an
unchecked radio as a solid grey disc, so on the close-reason dialog, the list filter menus and the upload page every
choice looks selected or disabled. Checkbox borders are equally faint.

## Scope

- One base style for `input[type=radio]` and `input[type=checkbox]` in `tailwind/input.css`: no native appearance, a
  transparent fill with a ring that reaches 3:1 in both themes, the brand fill when checked (a dot for a radio, a tick
  for a checkbox), an indeterminate bar, and the disabled look.
- The `Switch` (an `sr-only` checkbox) is unaffected.
- `mockups/` share the stylesheet; the mocks that show radios (close reason, filter menus, upload) are checked.

## Acceptance criteria

- [x] In dark, unchecked radios on the close-reason dialog, the filter menus and the upload page are a ring on the
      surface, not a filled disc
- [x] Checked radios and checkboxes read as checked in both themes, unchecked checkbox borders reach 3:1
- [x] Light mode looks as before apart from the control shape
- [x] Mock and real match at 1440, 820 and 390 in both themes

## Comments

2026-12-18 (triage): ready-for-agent.

**Claude, 2026-12-18.** Done. Radios and checkboxes are drawn in the base layer (a `muted-foreground` ring, the ring
token when checked, a tick, a bar for indeterminate, `accent-success` keeps the diff's green Viewed box; forced colours
fall back to native). The colours are `!important` so the base rule beats the `border-input` and `accent-*` utilities
still on older call sites. A radio group with nothing checked matches `:indeterminate`, so only checkboxes get the bar.
Checked on the throwaway server and the mocks: close reason, the Author filter menu, upload, the review dialog, at 1440,
820 and 390 in both themes.
