# 05: Collapsible older notes and release download totals

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: 04

Spec: [../spec.md](../spec.md)

## What to build

Older releases fold away; every release shows its total.

- `ReleaseView.Expanded`: true for a draft and for the first three non-draft releases in list order; false for the rest.
- `releases.templ`: a release that is not `Expanded` and has notes or files puts its notes (with the "Read the full notes"
  link) and its files inside a closed `<details>` whose summary reads "Show notes and files" with a rotating ▸. The title,
  tag, badge and meta line stay visible. The summary sits above the card's stretched link (`relative z-10`) so it
  toggles instead of navigating. A release with neither notes nor files has no disclosure.
- The meta line gains the release total when above 0: "2 attached files · 1,300 downloads"; "1 download" for one.
- `downloadCountLabel` formats with thousands separators (`1,204 downloads`); the detail page and every other caller use
  the same helper.
- One small inline script: on load and `hashchange`, if the hash targets a card (or an element inside one) within a
  closed `<details>`, open it. Keyboard and screen-reader users get the native disclosure.
- `docs/` has no releases page to update beyond a one-line mention if `docs/api-reference.md` describes the list; check.

## Acceptance criteria

- [ ] With 5 published releases and a draft: the draft and the newest three are open, the oldest two collapsed
- [ ] A collapsed release with no notes and no files has no disclosure
- [ ] `/releases#rel-<id>` for a collapsed release opens it and scrolls to it, on load and on an index click
- [ ] The summary toggles without navigating; the card's other area still opens the release
- [ ] Totals and separators render on the list, with "1 download" for one
- [ ] Checked live at 1440, light and dark, against `mockups/releases.html`; reduced-motion keeps no rotation animation
