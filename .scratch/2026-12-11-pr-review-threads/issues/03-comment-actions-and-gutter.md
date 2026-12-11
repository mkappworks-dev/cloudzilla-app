# 03: Comment actions and the gutter "+"

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent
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

- [ ] The menu shows Edit only to the author and Delete only to the author or a writer (templ test)
- [ ] Delete asks before sending; Cancel leaves the comment (mock and real page)
- [ ] The "+" on a deleted row requests the form with `side=left` and the old line, and that form posts
      `diff_side=left` (templ and handler tests on the form output)
- [ ] The resulting left-side thread renders under the deleted row (templ test)
- [ ] The "+" is invisible until hover or focus, and reachable by Tab (real page, keyboard)
- [ ] No bare "×" remains in `line_comments.templ`
- [ ] Mock and real Files tab checked at 1440, light and dark
