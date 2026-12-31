# Wiki

Each repository has a wiki of Markdown pages, stored as files in a bare git repository at
`<git.repos_root>/<owner>/<repo>.wiki.git`. It is created by the first page save, on a `main` branch, and moves with the
repository when it is deleted, restored, purged or transferred. Pages are not cloneable over HTTP or SSH: the web editor
and `CodeService` are the only writers.

## Pages

- A page is `<slug>.md` at the root of the wiki tree. A slug matches `^[A-Za-z0-9_-]{1,100}$` (`validWikiSlug`);
  anything else is 400. The forms take spaces as well and send hyphens for them (`wikiNamingRule`).
- `/{owner}/{repo}/wiki` redirects to the `Home` page, unless it has a `q` parameter: then it is the wiki's
  [search](#search).
- The sidebar lists pages in the order of the `.order` file (one slug per line), then any page it does not name
  alphabetically. A page's title is its first heading.
- Every save, rename, delete and reorder is one commit authored by the signed-in user (`UserService.CommitAuthor`).
- Renaming a page (`new_slug` on save) rewrites `.order` in the same commit, so its sidebar position survives. A
  `new_slug` that already exists is 409.

## History

A page's history is its **revisions**: the commits that changed `<slug>.md`, newest first. A reorder changes only
`.order` and is not a revision of any page. A commit that removes `<old>.md` and adds `<new>.md` with the same blob is a
rename. A rename is a revision, and the walk carries on under the old name, so a renamed page keeps the history it had.
A page deleted and created again starts a new history at the creation.

The web editor writes one parent per commit, but an imported or pushed history can hold merges. `CodeService` walks
first parents from HEAD and compares root-tree entry hashes, reading no blobs and stopping at the page's creation.
`WikiPageLastEdits` finds the newest revision of many pages in one walk. A revision's author is the commit author,
linked to the account whose address matches it (as on the commit list). Otherwise the author is shown as the git name.
Its date is the author time.

Each page shows "Last edited by … on … · History (N revisions)" under its title. The history page lists the revisions
with their message, author, date and short SHA. A revision page shows:

- the changes against the page's previous revision (the whole file as added for the first);
- a notice when it is not the newest;
- in a closed disclosure, the Markdown rendered as it was, through the same renderer as the page.

There is no restore: copy from the rendered text into the editor. The history routes need two path segments after
`wiki`, so a page named `history` still renders at `/wiki/history`.

## Imported wikis

An [import](./repo-import.md) from GitHub or GitLab can bring the source's wiki with its history, onto `main`. Up to two
commits by the importer follow:

1. **Names.** A page whose name isn't a valid slug gets one: `Setup (v2)` becomes `Setup-v2` and `guides/setup` becomes
   `guides-setup`, with a number when two collide. GitLab's `home` becomes `Home`. This commit changes no text, so the
   page's history carries on under its old name.
2. **Links and images.** Links between pages point here, and the wiki's images become attachments.

Files that aren't Markdown pages, and pages over 1 MB, leave the current version, stay in the history and are listed in
the import's report. If someone saved a page here before the wiki arrived, the wiki isn't imported.

## Search

Every wiki page's sidebar has a search form that submits `GET /{owner}/{repo}/wiki?q=…`. Search lives on the wiki home
route because every other path segment after `wiki` is a page name (`search` would shadow a page). Without `q`, the
route still redirects to `Home`.

- `CodeService.WikiSearch` matches each whitespace-separated word, ignoring case, as a substring of the page's slug or
  Markdown (which holds its title, the first heading). Every word must match. Words under 2 characters are dropped, and
  a query with none left answers "Use at least 2 characters." A blank one answers "Type a word to search."
- Results rank pages with a title or slug match first, then by the number of matches, then in sidebar order.
- There is no index: the HEAD tree is read per request. Pages over 1 MiB are skipped, at most 50 results are shown, and
  the query is cut at 200 characters.
- Each result shows its title, a snippet, the match count and the page's last edit, which `WikiSearch` fills from one
  history walk for all results. It shows the slug only when that isn't the title with hyphens.
- The snippet is the first line after the title that still matches once `plainMarkdownLine` drops its Markdown syntax.
  It is cut to about 160 characters around the match. Fenced code is kept as written. The title and snippet are text
  segments with a match flag, so the template marks matches without `templ.Raw`.
- No match shows an empty box with Clear search and, for writers, Create page.
- Below `lg` the sidebar comes first, with the page list folded behind a Pages button. Search stays in view above it,
  except on the new and edit pages. There it folds away too, so that it doesn't look like one of the form's fields. The
  search page has one box, above its results, and none in the sidebar.
- Access is the page's: `CanRead`, 404 for a private wiki the viewer cannot read and for a disabled wiki.

## Access

| Action                        | Needs     | Refusal                                |
| ----------------------------- | --------- | -------------------------------------- |
| View a page                   | CanRead   | 404, so a private wiki is not revealed |
| Create, edit, rename, reorder | CanWrite  | 403                                    |
| Delete a page                 | CanManage | 403                                    |

The wiki can be turned off per repository with the **Wiki** feature toggle in repository settings
(`repositories.allow_wiki`, migration 058). A disabled wiki answers 404 on every route above. It also answers 404 when a
repository named `<repo>.wiki`, created before that suffix was reserved, holds the directory.

## Rename and transfer

A [rename or transfer](./repo-rename.md) moves `<repo>.wiki.git` together with `<repo>.git`, so the pages, their history
and `.order` follow the repository. An old wiki URL redirects with the rest of the old path, query and slug kept. The
status is `301` for a `GET` and `308` for the `POST` and `DELETE` API calls. A repo with no wiki directory yet is
renamed without one. If the new path already holds a wiki directory, or a `<new>.wiki` repo holds it as its git dir, the
rename is refused with `409`. So a repo never takes over another's wiki.

## Storage and conflicts

The wiki's disk use counts toward the owner's storage [quota](./configuration.md#quotas). A save at or over it returns
`403` (the same message as a web commit). A successful save, delete or reorder re-measures the repository. A change
commits against the branch tip it read. If a push moved the branch meanwhile, the request returns `409` and the client
reloads and retries (`service.ErrRefMoved`, as for [pr-merge](./pr-merge.md#merge-flow)).

## Routes

| Method | Path                                        | Auth                | Description                                                                                         |
| ------ | ------------------------------------------- | ------------------- | --------------------------------------------------------------------------------------------------- |
| GET    | `/{owner}/{repo}/wiki`                      | Optional            | Redirect to `Home`; with `?q=`, search the wiki                                                     |
| GET    | `/{owner}/{repo}/wiki/new`                  | Required, CanWrite  | New page form                                                                                       |
| GET    | `/{owner}/{repo}/wiki/{slug}`               | Optional            | A page                                                                                              |
| GET    | `/{owner}/{repo}/wiki/{slug}/edit`          | Required, CanWrite  | Edit form                                                                                           |
| GET    | `/{owner}/{repo}/wiki/{slug}/history`       | Optional            | Revisions, 30 per page (`?page=`, clamped); 404 when there are none                                 |
| GET    | `/{owner}/{repo}/wiki/{slug}/history/{sha}` | Optional            | One revision and the page as it was; `{sha}` (7–40 hex) must name a revision of this page, else 404 |
| POST   | `/api/v1/repos/{owner}/{repo}/wiki/{slug}`  | Required, CanWrite  | Create or update: `content`, `message`, `new_slug`; 303 to the page                                 |
| POST   | `/api/v1/repos/{owner}/{repo}/wiki/order`   | Required, CanWrite  | `order`: comma-separated slugs; 200                                                                 |
| DELETE | `/api/v1/repos/{owner}/{repo}/wiki/{slug}`  | Required, CanManage | Delete a page; HTMX gets 200, otherwise 303 to the wiki                                             |

The `order` route sits before `{slug}`, so a page cannot be named `order` through the API.
