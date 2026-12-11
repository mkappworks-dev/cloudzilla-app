# Command palette matching, filter menus and out-of-range pages

Created: 2026-12-11
Category: enhancement
Status: done
Blocked by: —

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/search-and-filter-feedback` | `.worktrees/fix+search-and-filter-feedback` | `fix(search): palette word matching, author menu and filter feedback` | polish (wave 3 re-score) | M | Interaction +0.2, Edge +0.2, Features +0.1 |

## Problem

Found by the wave 3 re-score.

1. The ⌘K palette matches repositories by prefix only: `bright` finds `siteadmin/bright-harbor`, `harbor` finds nothing (verified against `/search/palette`). With no matches it shows only "Search all of Cloudzilla" above a blank panel (Codex, Claude; `command-palette`).
2. The account PR list's Author menu offers only `@me` (Claude; `account-pulls-filtered`).
3. An unknown qualifier (`bogus:value`) gives an empty list with no note, while a bad value for a known one warns (Codex, Claude; `issues-filter-invalid`). Wave 2 kept unknown keys silent on purpose (`std::vector`, `12:30`); both reviewers flagged it again, so the decision is back for triage.
4. `?page=2` on a one-page list silently shows page 1 (Claude; `issues-page-2`).

## Scope

- Match a repository name at any word boundary (`-`, `_`, `/`), not only its start, and give the empty result a "No direct matches" line.
- Fill the Author menu from the authors in the result set, with the type-to-filter box the repo menu has.
- Unknown keys that look like qualifiers warn only when the key is a plain word and the list is empty (maintainer, 2026-12-11).
- An out-of-range page shows an empty state with a link to the last page.

## Files

- `internal/store/search_store.go` (`SuggestRepos`), `internal/view/layout/palette.templ`, `fragments/palette_results.templ`
- `internal/listquery/`, `pages/account_pulls.templ`, `components/pagination.templ`
- `mockups/` palette in `shell.js`, `my_pulls.html`, `issues.html`

## Acceptance criteria

- [x] The palette finds a repository by any word of its name and says when nothing matched
- [x] The account Author menu lists real authors
- [x] Out-of-range pages explain themselves
- [x] Mocks updated, light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-11 (wave 3 re-score): opened by ticket 22; needs-triage: item 3 reopens a wave 2 decision.

2026-12-11 (triage, maintainer): item 3 decided. An unknown key warns only when it is a plain word (letters, one colon,
a value that doesn't start with `:` or `/`) and the list came back empty, so `std::vector`, `12:30`, URLs and queries
with results stay silent. `ready-for-agent`.

2026-12-11 (done): built in `fix/search-and-filter-feedback`.
- Palette: repository names match at the start of any word (`-`, `_`, `.`), a name starting with the query ranks
  first, and a query with only the search row says "No direct matches."
- Author menu (account issue and pull request lists): @me plus the authors on the current page and any filtered
  author. It lists the page's authors, not every author across all pages, which would need a second query; the menu's
  type-to-filter box appears past eight names, as on the other menus.
- Out-of-range page: the list keeps showing the last page and says "There's no page N, so this is page M, the last
  one." rather than an empty state, so the rows the visitor came for stay on screen.
- Unknown keys: the notice names the filters the list accepts.
