# Projects: Close is the only page action; card dialog does not say it saves

Created: 2026-12-22
Category: enhancement
Status: done

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex findings 31 and 32; Claude shard 4 (3, 5, 6 and 7).
States `project-detail-board`, `project-detail-cards`, `project-card-move-menu`, `w15-project-edit-dialog`.

## Problem

Close project is the only visible page action, with no Edit beside it. The card dialog mixes inline edits with no save
status, and Delete leads its footer. The card menu moves between columns only.

## Scope

- A project menu with Edit, Close and Delete, as on the list
- The card dialog says when a change is saved; Delete moves to the far end
- The card menu also moves a card up, down, to the top and to the bottom

## Acceptance criteria

- [x] A project can be edited from its board
- [x] A card can be reordered without dragging
- [x] Mock and real match in both themes

## Comments

- Claude, 2026-12-22: Two corrections to the problem. The card dialog did show "Saving…" and "Saved" beside each field,
  for two seconds; what it lacked was a lasting statement, so the footer now has one. And "Move to column" in the card
  menu did nothing at all on `main`: it looked for the target column inside the menu's own component. That is fixed here,
  since moving without dragging depends on it.
- Claude, 2026-12-22: After review, the card menu follows the card's current column, so a move can be undone without a
  reload, and the board lost its edge fade, which cut the menu off. A keyboard check in `tests/a11y` moves a card and
  moves it back.
- Claude, 2026-12-22: At the user's request the cards changed too. The drag grip is gone, since the whole card drags; the
  title comes first, and the number, state, due date and assignees share the bottom line. A dragged card leaves its
  place, an outline shows where it will land, and it lands there instead of at the end of the column.
- Claude, 2026-12-22: Card and milestone previews now show the description as plain text (`markdown.Excerpt`). They
  printed the Markdown source, such as `**bold**` and `- [x]`.
- Claude, 2026-12-22: At the user's request the board cards no longer print the description. An icon on the bottom line
  says there is one; the card dialog shows it, and the board search still matches it.
- Claude, 2026-12-22: Card titles stop at two lines, with the whole title on hover and in the dialog. The three-line limit
  they had never applied, because `block` overrode it.
