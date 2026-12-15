# 01: Wiki revisions in the service, and a last-edited line

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: —

Spec: [../spec.md](../spec.md)

## What to build

The service can say which commits changed a page, and the page shows who edited it last. Nothing else changes on screen.

- `CodeService.WikiPageRevisions(owner, repo, slug, page, perPage)`: revisions newest first, each with SHA, message,
  author name, author address, author time and the resolved account (`AuthorUsername`, as the commit list does), plus
  the total count. A root-tree entry comparison per commit, no blob reads, stops once the page is exhausted. Follows a
  rename (same blob, old name removed in the same commit); a delete and re-create starts afresh.
- `CodeService.WikiPageLastEdits(owner, repo, slugs)`: one walk, a map of slug to its newest revision, for any number of
  slugs. Empty wiki or missing page: no entry, no error.
- `WikiPageMeta.UpdatedAt` stops being the wiki's HEAD time for every page: fill it from `WikiPageLastEdits`, or drop
  the field if nothing reads it.
- `wiki_page.templ`: under the title, "Last edited by *user* on *date* · History (N revisions)", the user linking to
  their profile; the history link targets ticket 02's route. Not shown when the page does not exist. Match
  `mockups/wiki.html` and the five other `wiki_*.html` page mocks.
- `GLOSSARY.md`: **Wiki revision**. `docs/wiki.md`: a "History" section (what a revision is, rename, reorder).

## Acceptance criteria

- [ ] Revisions list a page's commits newest first and exclude a reorder that touched only `.order` (service tests)
- [ ] A renamed page's revisions include those under its old name; a deleted and re-created page starts at the creation
      (service tests)
- [ ] `WikiPageLastEdits` for five slugs reads each commit once (test counts commit reads or walks once by construction)
- [ ] An author address with no account shows the name unlinked
- [ ] The page shows the last-edited line with the right author and date, and omits it for a missing page
- [ ] Checked live at 1440, light and dark, against `mockups/wiki.html`
- [ ] Glossary and `docs/wiki.md` updated
