# Board stage picker on phones

Created: 2026-12-18
Category: enhancement
Status: done

Spec: [../spec.md](../spec.md).

## Scope

- `internal/view/pages/project_detail.templ` and `cmd/server/frontend/static/kanban.js` (whichever holds board state):
  below `sm`, a stage strip (`role="tablist"` or buttons with `aria-pressed`, one per column with its card count,
  `data-scroll-strip`) above the board; the board shows only the chosen column at full width. Default: the first
  column. The choice survives an htmx card refresh within the page.
- From `sm` up the strip is hidden and every column shows as today.
- Drag and drop, filters and the card dialog keep working; moving a card to another stage on a phone uses the card's
  existing Status/column control.
- Mock: `project_board.html`.

## Acceptance criteria

- [x] At 390 the board shows one full-width column and a strip naming every column with counts; choosing another
      shows that column
- [x] Filtering still updates the counts and cards of the shown column
- [x] At 820 and 1440 the board is unchanged (1440 pixel-identical before/after)
- [x] Mock matches, verified at 1440, 820 and 390, light and dark

## Comments

Claude, 2026-12-18: the board has no htmx card refresh; a card or column change reloads the page. The chosen stage is
kept per tab in `sessionStorage` (`cz-board-stage-<project id>`), so it survives that reload.
