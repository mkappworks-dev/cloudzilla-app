# All-results search lists 20 issues before one user, and the stop-word message is odd

Created: 2026-12-15
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-10-dashboard-insights-search` | `.worktrees/fix+wave-10-dashboard-insights-search` | — | polish (wave 10 findings) | S | IA +0.1, Content +0.05 |

## Problem

`search`, `search-unknown-type`: Issues show 20 rows with "View all 76" while Pull requests (12), Users (4) and Organizations get no preview, and the Code tab has no count (Claude, Codex). `search-stop-words`: "No results found for the." ends with a period that merges into the query. `search-unknown-type` silently falls back to All.

Shot names refer to the wave 10 capture; the screenshots are not kept in the repository.

## Scope

- Cap each category preview at five rows with a View all link; show the Code count when it is cheap, or say it is counted on open.
- Put the query in quotes in the empty message; when `type` is unknown say "Showing all results".

## Files

`internal/view/pages/search.templ`, `internal/handler/search_handler.go`.

## Acceptance criteria

- [x] The states named above are fixed in light and dark at 1440
- [x] The matching page in `mockups/` changes in the same PR when the layout or copy does

## Verification

Seeded throwaway server, the named states at 1440 in light and dark, checked against the shot names above.

## Comments

2026-12-15 (wave 10 re-score): opened by ticket 22.

2026-12-15 (implementation): The All tab previews five rows per category (`service.SearchPreviewPerGroup`), each with a "View all
N" link when more match, so Pull requests, Users and Organizations are no longer pushed below 20 issues. The Code tab
says "counted on open" because code search only runs on its own page. The empty message quotes the query
(`No results found for “the”.`), and an unknown `type` shows "Showing all results" (`SearchResults.TypeFallback`).
Checked at 1440 in light and dark on a seeded throwaway server; `mockups/search.html` and `docs/api-reference.md`
match.
