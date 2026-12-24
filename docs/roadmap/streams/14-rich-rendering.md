# 14. Rendering: Jupyter, CSV and math

| Field      | Value                                                             |
| ---------- | ----------------------------------------------------------------- |
| Status     | `ready-for-agent`                                                 |
| Blocked by | —                                                                 |
| Release    | v0.18.0                                                           |
| Effort     | M                                                                 |
| Branch     | `feat/rich-rendering`                                             |
| Worktree   | `.worktrees/feat+rich-rendering`                                  |
| PR title   | `feat(code): render Jupyter notebooks, CSV tables and KaTeX math` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Jupyter notebooks rendered in the code browser, outputs included, with sanitised HTML.
- CSV/TSV files as sortable tables, capped in size.
- KaTeX math in Markdown (`$…$`, `$$…$$`, fenced `math`).

## Read first

- `docs/code-browser.md`
- `docs/architecture.md`
- `CLAUDE.md` (Static assets)

## Watch for

- Notebook outputs carry HTML and JavaScript: never trust them.
- New JS and CSS go under `cmd/server/frontend/` and are referenced through `assets.URL`.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-rich-rendering/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
