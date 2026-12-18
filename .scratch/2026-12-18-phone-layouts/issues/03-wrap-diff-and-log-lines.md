# Wrap diff and log lines on phones

Created: 2026-12-18
Category: enhancement
Status: done

Spec: [../spec.md](../spec.md).

## Scope

- `internal/view/components/diff_table.templ` (`DiffHunkTable`, used by the commit and compare pages): the code cell
  wraps below `sm` (`max-sm:whitespace-pre-wrap max-sm:wrap-anywhere`), line-number cells stay top-aligned.
- `internal/view/pages/pr_files.templ`: with no stored `wrap` choice, the Wrap lines toggle starts on when
  `matchMedia('(width < 40rem)')` matches; a stored choice wins. The button's pressed state reflects it.
- `internal/view/pages/actions_run.templ`: log lines (`data-line` spans and the search-result table) wrap below `sm`.
- No per-file collapse, split view or diff navigation changes (owned by `feat/commit-diff-navigation`).
- Mocks: `commit.html`, `pr_files.html`, `actions_run.html`.

## Acceptance criteria

- [x] At 390 a long diff line on the commit and Files pages wraps inside the card (the code cell's `scrollWidth <=
      clientWidth`), and a long log line wraps in the run page
- [x] On the Files page at 390 Wrap lines shows pressed with nothing stored; after turning it off and reloading it
      stays off
- [x] At 820 and 1440 nothing changes (1440 pixel-identical before/after)
- [x] Mocks match, verified at 1440, 820 and 390, light and dark

## Comments

Claude, 2026-12-18: wrap mode on the Files page also needed `.diff-expander-header` (a wrap-only CSS rule in
`tailwind/input.css`): the expander row's truncated hunk header kept the table as wide as its full text, so wrapped
lines still scrolled. Left as is: inline thread cards (`fragments/line_comments.templ`,
`w-[min(760px,calc(100vw-3.5rem))]`) are about 18px wider than the diff card at 390, so a diff with a thread still
scrolls a little; that markup is thread territory.

**Claude, 2026-12-18.** Review-thread cards were sized `min(760px, 100vw - 3.5rem)`, 18px wider than their cell at 390
(the page gutter, card border and cell padding take 4.625rem) and 14px wider at 820, so a diff with a thread scrolled.
They now use `100vw - 4.625rem`; 1440 is unchanged. The mock's 132–214 expander row sat inside a suggestion's table
since #389; it now ends the unified diff, as in the split view.

**Claude, 2026-12-18.** After #421 the seed has a suggested change, whose cells lacked the mock's `diff-code` class, so
Wrap lines skipped them and the suggestion scrolled 167px at 390. Both cells now carry it.
