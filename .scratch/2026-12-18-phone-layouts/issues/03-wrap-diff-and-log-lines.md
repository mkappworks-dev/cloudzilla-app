# Wrap diff and log lines on phones

Created: 2026-12-18
Category: enhancement
Status: ready-for-agent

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

- [ ] At 390 a long diff line on the commit and Files pages wraps inside the card (the code cell's `scrollWidth <=
      clientWidth`), and a long log line wraps in the run page
- [ ] On the Files page at 390 Wrap lines shows pressed with nothing stored; after turning it off and reloading it
      stays off
- [ ] At 820 and 1440 nothing changes (1440 pixel-identical before/after)
- [ ] Mocks match, verified at 1440, 820 and 390, light and dark
