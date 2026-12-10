# Command palette matching, filter menus and out-of-range pages

Created: 2026-12-11
Category: enhancement
Status: needs-triage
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
- Decide (maintainer) whether unknown keys that look like qualifiers warn, e.g. only when the key is a word and the whole query matches nothing.
- An out-of-range page shows an empty state with a link to the last page.

## Files

- `internal/store/search_store.go` (`SuggestRepos`), `internal/view/layout/palette.templ`, `fragments/palette_results.templ`
- `internal/listquery/`, `pages/account_pulls.templ`, `components/pagination.templ`
- `mockups/` palette in `shell.js`, `my_pulls.html`, `issues.html`

## Acceptance criteria

- [ ] The palette finds a repository by any word of its name and says when nothing matched
- [ ] The account Author menu lists real authors
- [ ] Out-of-range pages explain themselves
- [ ] Mocks updated, light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-11 (wave 3 re-score): opened by ticket 22; needs-triage: item 3 reopens a wave 2 decision.
