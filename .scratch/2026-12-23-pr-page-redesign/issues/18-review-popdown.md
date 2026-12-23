# Review changes opens under its button

Created: 2026-12-23
Category: enhancement
Status: ready-for-agent
Blocked by: 17

Spec: [../spec.md](../spec.md).

## What to build

Review changes and Finish review open their box right under the button, so the diff stays in view while you write. On
tablets and phones it is a bottom sheet.

## Scope

- `review_dialog.templ` uses the script from ticket 17 in place of the centred modal, on Overview and Files changed.
- The box scrolls between a fixed header and footer when there is little room, and opens above the button only when
  that has more.
- Cancel, Escape, a click outside and the button close it. The summary and verdict typed so far are kept.
- The rules for the summary, the verdicts an author may give and Discard pending review… don't change.

## Acceptance criteria

- [ ] The diff can be scrolled while the box is open, and the box stays on screen
- [ ] The rule messages, `HX-Retarget` errors and the discard confirmation still work inside it
- [ ] `review_dialog_test.go` passes, with the opener's `aria-expanded` covered
