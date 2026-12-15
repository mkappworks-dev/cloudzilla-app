# 08: Stars page: search, sort and paging

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: —

Spec: [../spec.md](../spec.md)

## What to build

- `StarService.ListByUser` takes a filter (query, language, sort, page) and returns a page and the total, with the
  matching in `StarStore` SQL; the inline language filtering and sorting in `PageAccountStars` moves there. Query
  matches `owner/name` and description, contains, wildcards escaped. Sorts: recently starred (default), name, recently
  updated, most stars. The language chips list is computed from all of the user's stars, not the current page.
- `pages/account_stars.templ`: the toolbar drawn in `mockups/stars.html` (labelled search and Sort select) above the chips; the
  chips, search and sort keep each other in their URLs; `components.Pager`; a "No starred repositories match" state with
  Clear search.
- The profile Stars tab is unchanged. `docs/api-reference.md` or access docs only if the page is documented.
- Mocks: already drawn in the standing mock (see COVERAGE); build to match, and fix the mock only if the build forces a change. Drawn: toolbar, sort and the no-match state into `mockups/stars.html`.

## Acceptance criteria

- [ ] Search, language and each sort return the right rows and compose (store test)
- [ ] The language chips do not change with the search or page
- [ ] Paging keeps the filters; a page past the end clamps
- [ ] The no-match state shows its own message, not "No starred repositories."
- [ ] `mockups/stars.html` and the real page checked at 1440, light and dark

