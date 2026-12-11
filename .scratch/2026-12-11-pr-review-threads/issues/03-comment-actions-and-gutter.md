# 03: Comment actions and the gutter "+"

Created: 2026-12-11
Category: enhancement
Status: done
Blocked by: 02

Spec: [../spec.md](../spec.md) (Comment actions and the gutter)

## What to build

- Replace the "×" with a "⋯" button ("Comment actions") opening the existing dropdown: Edit (author only, inline form on
  the existing update endpoint), Copy link (`#thread-<id>`), Delete comment… (author or writer) with a confirm dialog
  naming the file and line (L3).
- The "+" sits in every unified-diff row, context and deleted rows included, hidden until the row is hovered or holds
  focus (L4). A deleted row's form posts `diff_side=left` with the old line number: the form endpoint takes a `side`
  parameter and the form template stops hard-coding `right`.
- Mocks: L3 and L4 into `pr_files.html`; sections removed from the options page.

## Acceptance criteria

- [x] The menu shows Edit only to the author and Delete only to the author or a writer (templ test)
- [x] Delete asks before sending; Cancel leaves the comment (mock and real page)
- [x] The "+" on a deleted row requests the form with `side=left` and the old line, and that form posts
      `diff_side=left` (templ and handler tests on the form output)
- [x] The resulting left-side thread renders under the deleted row (templ test)
- [x] The "+" is invisible until hover or focus, and reachable by Tab (real page, keyboard)
- [x] No bare "×" remains in `line_comments.templ`
- [x] Mock and real Files tab checked at 1440, light and dark (also 768 and 390; real page on a throwaway server)
