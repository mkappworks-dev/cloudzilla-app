# 02: Wiki history and revision pages

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: 01

Spec: [../spec.md](../spec.md)

## What to build

Two read-only pages, per the mocks `wiki_history.html` and `wiki_revision.html`.

- `GET /{owner}/{repo}/wiki/{slug}/history`: the page's revisions, 30 per page (`?page=`), each with message, author
  (linked), date, short SHA and a "Changes" button; the newest marked "Current". Wiki sidebar and search form as on every
  wiki page. 404 when the page has no revisions.
- `GET /{owner}/{repo}/wiki/{slug}/history/{sha}`: `{sha}` is 7–40 hex characters naming a revision of this page, else
  404 (a commit of another page included). Shows the revision's message, author, date and "revision N of M"; a notice
  when it is not the newest ("This is an earlier revision", with links to the current page and all revisions); the
  changes against the parent revision's file, the whole file added for the first; and the Markdown rendered as it was in
  a closed disclosure, through the same renderer as the page.
- `CodeService.WikiPageRevision(owner, repo, slug, sha)` returns the changes and the content. Reuse `buildHunks` and the
  diff renderer in `components/diff_table.templ` if their inputs fit; otherwise a small wiki table, and the PR says why.
- Access: `CanRead`, a disabled wiki 404, a private wiki 404 to anyone without read access (same helper as
  `PageWikiPage`). Routes in `router.go` with `optAuthMW`.
- Page header links: the revision page breadcrumb `repo · Wiki · page · History · sha`.
- `docs/wiki.md` routes table gains both rows.

## Acceptance criteria

- [ ] History pages and the last page of a 31-revision history work; an out-of-range `?page=` shows the last page
- [ ] The first revision shows the whole page as added; a later one shows only its changes
- [ ] A SHA from another page, a non-hex SHA and a page with no revisions are 404
- [ ] A private wiki is 404 to an anonymous viewer and to a user without read access; a disabled wiki is 404
- [ ] A page literally named `history` still renders at `/wiki/history`
- [ ] Rendered Markdown uses the page renderer (mentions linked, sanitised)
- [ ] Both pages match their mocks at 1440, light and dark, checked live; `docs/wiki.md` updated
