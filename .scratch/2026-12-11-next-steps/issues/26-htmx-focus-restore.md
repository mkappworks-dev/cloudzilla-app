# 26: Restore focus after in-place HTMX swaps

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent

Spec: [spec.md](../spec.md) (Stream 4: phones, touch and editors)

Type: QoL · Effort: M · Evidence: unverified: needs a browser walk of each swap

## Evidence

- Sidebar updates swap a target that contains the trigger with `outerHTML` (for example `#maintainer-section`, `issue_detail.templ:263-264`), so focus falls to `<body>`
- `docs/htmx-patterns.md` has no guidance on focus

## User impact

Keyboard and screen-reader users lose their place after every sidebar edit; wave 3 scored Accessibility lowest (7.75).

## What to build

- [ ] An `htmx:afterSwap` helper restores focus by id or `data-focus-after`
- [ ] Documented in `docs/htmx-patterns.md`
- [ ] Fold into the ticket 22 re-score's Accessibility checks
