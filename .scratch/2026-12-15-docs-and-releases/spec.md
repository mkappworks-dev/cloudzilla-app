# Docs and releases: wiki history, attribution and search; release index and collapsible notes

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent

Parent: "Feature gaps" item 7 of the [wave 10 re-score](../2026-11-06-uiux-desktop-9.5/audit.md#feature-gaps) ("wiki
history, attribution and search; release asset counts and a version index"). Docs to read first:
[wiki](../../docs/wiki.md), [code-browser](../../docs/code-browser.md), [storage](../../docs/storage.md),
[htmx-patterns](../../docs/htmx-patterns.md). Vocabulary: the "Repositories" and "Releases" sections of
[GLOSSARY.md](../../GLOSSARY.md). Design input: `mockups/wiki.html`, `wiki_history.html`, `wiki_revision.html`,
`wiki_search.html` and `releases.html`, checked at 1440 in light and dark.

| Branch                   | Worktree                             | PR title                                                                          |
| ------------------------ | ------------------------------------ | --------------------------------------------------------------------------------- |
| `feat/docs-and-releases` | `.worktrees/feat+docs-and-releases`  | `feat(wiki,releases): wiki history and search, release index and collapsible notes` |

One PR for every ticket below: one branch, commits per ticket. Tick a ticket's criteria and set `Status: done` in the
commit that finishes it.

## Problem Statement

A wiki page shows its content and nothing else. Every save is a commit in `<repo>.wiki.git`, but nobody can see who
last edited a page, when, or what changed, so a reader cannot tell whether a runbook is current and an editor cannot
undo-by-reading a bad edit. The sidebar's `WikiPageMeta.UpdatedAt` is the wiki's newest commit time copied onto every
page, so it is wrong for all but one. There is no way to find a page except scanning the sidebar, which does not scale
past a dozen pages.

The releases list is a single unbroken column of cards, every one with its full notes and files. A repository with 40
releases is a long scroll with no way to jump to `v1.3.0`, and old notes that nobody reads take as much room as the
latest. The list shows each file's download count and the number of attached files, but not how many times a release
as a whole was downloaded, so comparing releases means adding numbers by hand.

## Solution

**Wiki.** Each page shows "Last edited by *user* on *date* · History (N revisions)" under its title. History is a page
of **Wiki revisions**, newest first, each with its message, author, date and short SHA. A revision opens to the page's
changes in that commit, compared with the one before, and its rendered text. A search box in the wiki sidebar searches
page titles and text and lists matching pages with a highlighted snippet.

**Releases.** A "Versions" index beside the list links to every release by tag, with its status, date and total
downloads; below `lg` it folds into a disclosure above the list. The newest three published releases keep their notes
and files open; older ones collapse behind "Show notes and files", and a link to one (`#rel-<id>`) opens it. Each
card's meta line gains the release's total download count.

## Decisions

Settled from the code and docs without asking; each is cheap to reverse in review.

### Wiki

- **A Wiki revision** is one commit that changed a page's file (`<slug>.md`). A reorder, which touches only `.order`, is
  not a revision of any page. Glossary entry added in ticket 01.
- **History follows a rename.** When a commit removes `<old>.md` and adds `<new>.md` with the same blob, the walk goes on
  under the old name, and that commit is the revision whose message says "Rename". A page deleted and created again
  starts a new history at the creation; the earlier life is not shown.
- **The wiki's history is linear** (only the web editor writes it, `wikiMutateTree` and `commitSingleFile` each write one
  parent), so the walk is `repo.Log` from HEAD with a root-tree entry comparison per commit. It reads no blobs, and
  stops early when it has what it needs.
- **Attribution** is the commit's author. The account is found by address, as the commit list does (`AuthorUsername`);
  a commit whose address matches no account shows the author name unlinked.
- **Date** is the author time (`Author.When`), which equals the save time for a web save.
- **Per-page last edit** is computed by one walk for all the slugs a page needs (the page itself, or a search's results),
  never per slug. The sidebar shows no dates, so the list does not pay for them. `WikiPageMeta.UpdatedAt` becomes the
  page's own last edit, or goes if nothing reads it after ticket 01.
- **Revision URLs** are `/{owner}/{repo}/wiki/{slug}/history` and `/{owner}/{repo}/wiki/{slug}/history/{sha}`. Two or more
  path segments after `wiki`, so a page named `history` still works. `{sha}` is 7 to 40 hex characters and must name a
  revision of this page, else 404.
- **The revision view** shows the page's changes against the revision's parent (the whole file as added for the first
  revision) and, in a closed disclosure, the Markdown rendered as it was. It links to the current page and all
  revisions. It has no "restore": an editor copies from the rendered text into the editor.
- **Search** lives on the wiki home route, `GET /{owner}/{repo}/wiki?q=…`, because every other path segment after `wiki`
  is a page name (`new`, `order`, `search` would each shadow a page). No `q` keeps the redirect to `Home`.
- **Search semantics:** case-insensitive substring match, every whitespace-separated word must appear (page title,
  slug or text), words under 2 characters are refused with a message (like the issue search). Pages with a title or slug
  match come first, then by number of matches, then sidebar order. No index: the wiki is read from the HEAD tree per
  request, skipping blobs over 1 MiB, and shows at most 50 pages. The query is capped at 200 characters.
- **Snippet** is the first matching line of the Markdown, cut to about 160 characters around the match, returned as
  text segments with a "match" flag so the template highlights without `templ.Raw`.
- **Access** is the page's: `CanRead`, a disabled wiki 404, a private wiki not revealed. History and search add no
  new permission.

### Releases

- **What already ships:** each file's download count (migration 143), the attached-file count, and "Latest" semantics. This
  spec adds only the release total, the index and the collapse.
- **Total downloads** is the sum of the release's files' counts, in the meta line when above 0 ("2 attached files ·
  1,300 downloads"). Counts everywhere on the list get thousands separators (`1,204 downloads`).
- **The index** lists every release on the page, in list order, each as tag, a Latest, Pre-release or Draft marker, date
  and total downloads. Anchors are `#rel-<release id>`: a tag can hold characters an id cannot.
- **Collapse rule:** the first three non-draft releases in list order are open; every later release has its notes and
  files in a closed `<details>`. A draft is always open (only writers see it, and it is the thing they are working on).
  A release with no notes and no files has no disclosure.
- **A hash opens its card:** on load and `hashchange`, a `#rel-<id>` that points at or inside a closed `<details>`
  opens it. This is the one script the page gains.
- **No pagination.** The list stays unbounded, as today. Trigger to revisit: a repository whose list takes noticeably
  long to render or whose index runs past a screen's scroll; then page the list and keep the index to the page.

## Implementation Decisions

- Service: `CodeService.WikiPageRevisions(owner, repo, slug, page, perPage)`, `WikiPageRevision(owner, repo, slug, sha)`
  returning the file's changes and content at that commit, `WikiPageLastEdits(owner, repo, slugs)` and
  `WikiSearch(owner, repo, query)`, all in `code_service_wiki.go` or a sibling file. Only the history walk helper is
  shared; search reads the HEAD tree only.
- Reuse `buildHunks` and the existing diff renderer in `internal/view/components/diff_table.templ` where its inputs fit;
  if the PR diff table's inputs do not, a small wiki-specific table is acceptable. Say which in the PR.
- Handlers: `PageWikiHistory`, `PageWikiRevision` and the `q` branch of `PageWikiHome` in `wiki_page_handler.go`; routes
  in `router.go` beside the existing wiki GETs, `optAuthMW`. None is reachable before setup completes by design, so
  `internal/middleware/setup.go` needs no change.
- Views: `wiki_history.templ` and `wiki_search.templ` in `internal/view/pages/`; the last-edited line in
  `wiki_page.templ`; the search form in `wikiSidebar`; the index and `<details>` in `releases.templ`; view-models in
  `viewmodels_social.go` (wiki) and `viewmodels_repo.go` (`ReleaseView` gains `TotalDownloads`, `Expanded`).
- The new pages are not in `wiki_edit.templ` or `wiki_new.templ`, which gain only the sidebar's search form through
  `wikiSidebar`.
- Run `make generate-templ` after template edits; do not run `templ fmt`.

## User Stories

1. As a reader, I want to see who last edited a wiki page and when, so that I can judge whether it is current.
2. As a reader, I want that line to link to the author's profile, so that I know who to ask.
3. As an editor, I want a History link with the revision count on every page, so that I can find earlier versions.
4. As a reader, I want a page's revisions listed newest first with message, author, date and short SHA, so that I can
   scan what changed over time.
5. As a reader, I want to open one revision and see exactly what it changed, so that I can review an edit.
6. As a reader, I want the first revision to show the whole page as added, so that the view never looks empty.
7. As a reader, I want to read a page as it was at a revision, so that I can recover wording that was removed.
8. As a reader, I want a revision of an old page to say it is not the current page and link to the current one, so that
   I do not act on stale text.
9. As an editor, I want a renamed page to keep its history, so that renaming does not erase who wrote it.
10. As a reader, I want a revision link that names another page's commit to 404, so that links cannot cross pages.
11. As a reader of a long history, I want it paged, so that the page stays fast.
12. As a reader, I want a search box on every wiki page, so that I do not scan the sidebar.
13. As a reader, I want results to show each page's title, a highlighted snippet, its last edit and how many places
    matched, so that I can pick the right page.
14. As a reader, I want a title match ranked above a text match, so that "Release" finds the Release process page first.
15. As a reader, I want a search with several words to require all of them, so that results narrow as I type.
16. As a reader, I want a clear message for no results, a too-short query and an empty wiki, so that I know why.
17. As the owner of a private repository, I want wiki history and search to need read access and answer 404 otherwise,
    so that nothing leaks.
18. As a reader, I want a Versions index beside the releases list with each tag's status and date, so that I can jump to
    `v1.3.0`.
19. As a reader on a phone, I want that index in a disclosure above the list, so that it does not push the list down.
20. As a reader, I want older releases' notes collapsed, so that the latest stand out and the page is short.
21. As a reader, I want to open an old release's notes without leaving the list, so that I can skim them.
22. As a reader, I want a link to a collapsed release to open it, so that a shared `#rel-12` link shows what it points at.
23. As a maintainer, I want a draft to stay open, so that I can see what I am about to publish.
24. As a reader, I want each release's total downloads in its meta line and in the index, so that I can compare releases
    without adding.
25. As a reader, I want download counts with thousands separators, so that `1204` is read as 1,204.

## Testing Decisions

- Service tests build wiki repos with the existing helpers in `code_service_wiki_test.go`: history across saves, a
  rename, a delete and recreate, a reorder between two saves (not a revision), the first revision, a page that has never
  existed, and a revision SHA belonging to another page. Search tests cover ranking, multi-word AND, case, the 1 MiB
  skip, the 50-page cap, and a snippet with the match at the start and end of a long line.
- Handler tests in the router page-check style: 404 for a private wiki to an anonymous viewer, a disabled wiki, a bad SHA,
  a short query message, and a `q`-less `/wiki` that still redirects.
- Releases: a handler or view test that the first three non-draft releases are open, a draft and a release with nothing
  to show render no disclosure, and totals and separators render. The hash script is checked live.
- Each UI ticket is checked live at 1440 in light and dark against its mock, as for earlier waves.

## Out of Scope

Restoring a revision, comparing two arbitrary revisions, history of a deleted page, a history of `.order`, a wiki
JSON API, searching across wikis or in the instance-wide search, a search index, per-page authors in the sidebar,
paginating the releases list, a release changelog diff, per-day download statistics, and de-duplicated counts.

## Tickets

| #  | Ticket                                                                                  | Blocked by |
| -- | --------------------------------------------------------------------------------------- | ---------- |
| 01 | [Wiki revisions in the service, and a last-edited line](issues/01-wiki-last-edited.md)   | none       |
| 02 | [Wiki history and revision pages](issues/02-wiki-history-pages.md)                       | 01         |
| 03 | [Wiki search](issues/03-wiki-search.md)                                                  | 01         |
| 04 | [Releases version index](issues/04-releases-version-index.md)                            | none       |
| 05 | [Collapsible older notes and release download totals](issues/05-releases-collapse-totals.md) | 04     |
