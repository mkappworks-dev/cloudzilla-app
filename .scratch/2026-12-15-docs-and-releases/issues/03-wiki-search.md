# 03: Wiki search

Created: 2026-12-15
Category: enhancement
Status: done
Blocked by: 01

Spec: [../spec.md](../spec.md)

## What to build

Search the pages of one wiki, per `mockups/wiki_search.html`.

- A search form (`role="search"`, label "Search the wiki") at the top of `wikiSidebar`, so it appears on the page, new and
  edit views; it submits `GET /{owner}/{repo}/wiki?q=…`.
- `PageWikiHome`: no `q` parameter keeps the redirect to `Home`; `q` present renders the results page, with the same
  sidebar and a larger form prefilled with the query.
- `CodeService.WikiSearch(owner, repo, query)`: case-insensitive substring match over the HEAD tree's `.md` pages; every
  whitespace-separated word must match the title (first heading), the slug or the text; blobs over 1 MiB are skipped; at
  most 50 pages. Order: title or slug match first, then match count, then sidebar order. The query is trimmed and cut at
  200 characters.
- Each result: title, slug, a snippet (first matching line, about 160 characters around the match) as text segments with a
  match flag, the match count, and "Last edited by … on …" from `WikiPageLastEdits`.
- Messages, with `role="status"`: "N pages match “q”." (singular for 1), "No pages match “q”.", a blank query ("Type a
  word to search."), a query whose words are all under 2 characters ("Use at least 2 characters."), and an empty wiki
  (no pages to search).
- Access as the page: `CanRead`, a disabled wiki 404.
- `docs/wiki.md`: search semantics, limits and the route; the note that `/wiki` with no `q` still redirects.

## Acceptance criteria

- [x] `release` finds a page titled "Release process" above a page that mentions it once (service test)
- [x] `release process` returns only pages containing both words, in any order
- [x] Case is ignored; a match in the slug counts; a 1 MiB+ page is skipped without an error
- [x] 51 matching pages show 50
- [x] The snippet is correct with the match at the start and at the end of a long line, and the template escapes it
      (no `templ.Raw`; an `<script>` in a page shows as text)
- [x] Each message above renders; `/wiki` with no `q` redirects to `Home`
- [x] A private wiki is 404 to an anonymous viewer; a disabled wiki is 404
- [x] The sidebar form shows on the page, new and edit views; checked live at 1440, light and dark
- [x] `docs/wiki.md` updated
