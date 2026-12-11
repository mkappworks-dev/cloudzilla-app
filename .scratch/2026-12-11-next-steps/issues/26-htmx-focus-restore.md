# 26: Restore focus after in-place HTMX swaps

Created: 2026-12-11
Category: enhancement
Status: done

Spec: [spec.md](../spec.md) (Stream 4: phones, touch and editors)

Type: QoL · Effort: M · Evidence: unverified: needs a browser walk of each swap

## Evidence

- Sidebar updates swap a target that contains the trigger with `outerHTML` (for example `#maintainer-section`, `issue_detail.templ:263-264`), so focus falls to `<body>`
- `docs/htmx-patterns.md` has no guidance on focus

## User impact

Keyboard and screen-reader users lose their place after every sidebar edit; wave 3 scored Accessibility lowest (7.75).

## What to build

- [x] An `htmx:after:swap` helper restores focus by id or `data-focus-after`
- [x] Documented in `docs/htmx-patterns.md`
- [x] Fold into the ticket 22 re-score's Accessibility checks

## Comments

- Confirmed in a browser before the fix: Enter on Star, Watch or an issue's Pin left focus on `<body>`.
- The helper records focus on `htmx:before:request`, because `htmx-busy.js` disables (and so blurs) the trigger before
  the swap. When neither an id, `data-focus-key` nor `data-focus-after` matches, it focuses the control at the same
  position in the swapped region, which covers the label-flipping toggles (Star/Unstar, Pin/Unpin) without markup.
- Token Revoke carries `data-focus-after="#tokens-heading"` as the worked example for a swap that removes the control.
- Accessibility check added to the wave 4 re-score (`.scratch/2026-11-06-uiux-desktop-9.5/issues/22-polish-loop.md`).
