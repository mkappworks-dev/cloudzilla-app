# Search drops stop words and single letters, and an unknown type shows zeros

Created: 2026-12-14
Category: bug
Status: ready-for-agent

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-9-search-and-counts` | `.worktrees/fix+wave-9-search-and-counts` | — | polish (wave 9 findings) | S | Edge +0.1, Content +0.05 |

## Problem

1. Searching "a" finds 2 organizations and 4 users but 0 repositories, issues and pull requests, though
   `siteadmin/a11y-fixture` exists and many issue titles have words starting with "a" (`search`). The help line says every
   word is matched "as the start of a word". Repositories, issues and pull requests go through
   `to_tsquery('english', …)` (`internal/store/search_store.go`), whose English dictionary discards stop words such as
   "a", "the" and "is", so the query becomes empty and matches nothing; users and organizations use a prefix match and
   do find them.
2. `/search?q=a&type=repositories` (the real value is `repos`, but a hand-typed or old link can carry any word) shows
   every tab at 0 and no tab selected, then "No results found for a." (`search-unknown-type`). The tabs claim there are
   no users or organizations when the All tab shows 6 results.

## Scope

- When a word of the query is dropped by the text-search dictionary, still match it: use the `simple` configuration for
  prefix terms, or fall back to the prefix match the user and organization searches use. Keep ranking as it is for
  ordinary words.
- Treat an unknown `type` as All (or 404 the value), never as "count nothing".

## Acceptance criteria

- [ ] "a" finds `a11y-fixture` and the issues whose words start with "a", consistent with the help line
- [ ] An unknown `type` renders the All tab with real counts
- [ ] A store test for a stop-word query and a handler test for an unknown type
- [ ] No mock change unless the help line changes; the PR says which

## Verification

Seeded throwaway server: `/search?q=a`, `/search?q=the%20tracker` and `/search?q=a&type=repositories`, both themes.

## Comments

2026-12-14 (wave 9 re-score): opened by ticket 22. Wave 7's harness used `type=repositories` for "explore-selects", so
that shot showed this empty state rather than the repository results.
