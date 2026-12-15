# Project board filters

Created: 2026-12-15
Category: enhancement
Status: done
Blocked by: 01

Spec: [../spec.md](../spec.md).

## Scope

- `project_detail.templ` and `kanban.js`: a filter bar above the columns (search, Assignee with an Unassigned choice,
  Label, Type: issue, pull request, note), chips, "N of M cards · Clear filters", per `mockups/project_board.html`.
  Reuse the `ListFilterBar` classes; the board applies the filter in the browser over the cards it already renders.
- Grammar is the shared one: `assignee:`, `no:assignee`, `label:`, `type:`, free text over title, description and `#N`.
  State lives in the URL hash as `#q=...`, read on load and written on change, so a filtered board can be shared.
- Menus: OR within a menu, AND across menus. Column counts read "n of m" while filtering; an emptied column says "No
  matching cards".
- While a filter is active, cards are not draggable and the grip is hidden; the card's Move menu is unchanged. A
  one-line note beside the count says so. Cards a filter hides are still counted in column deletion prompts.
- Announce the result count in an `aria-live="polite"` region.
- Docs: a short section in the projects doc (or `docs/list-pattern.md` if none); standing mock `project_board.html`,
  `COVERAGE.md`.

## Acceptance criteria

- [x] Each filter and their combinations hide non-matching cards and update counts; Clear filters restores the board
- [x] A shared `#q=` URL reproduces the view; the card dialog, add card and Move menu still work while filtered
- [x] No drag is possible while filtered; dragging works again after clearing
- [x] Menus and chips are keyboard operable (`<details>` menus, button chips); the count is announced in a polite live region
- [x] Standing mock updated; verified at 1440 in light and dark
