# Wiki

Each repository has a wiki of Markdown pages, stored as files in a bare git repository at
`<git.repos_root>/<owner>/<repo>.wiki.git`. It is created by the first page save, on a `main` branch, and moves with the
repository when it is deleted, restored, purged or transferred. Pages are not cloneable over HTTP or SSH: the web editor
and `CodeService` are the only writers.

## Pages

- A page is `<slug>.md` at the root of the wiki tree. A slug matches `^[A-Za-z0-9_-]{1,100}$` (`validWikiSlug`);
  anything else is 400.
- `/{owner}/{repo}/wiki` redirects to the `Home` page.
- The sidebar lists pages in the order of the `.order` file (one slug per line), then any page it does not name
  alphabetically. A page's title is its first heading.
- Every save, rename, delete and reorder is one commit authored by the signed-in user (`UserService.CommitAuthor`).
- Renaming a page (`new_slug` on save) rewrites `.order` in the same commit, so its sidebar position survives. A
  `new_slug` that already exists is 409.

## History

A page's history is its **revisions**: the commits that changed `<slug>.md`, newest first. A reorder changes only
`.order` and is not a revision of any page. A rename is a revision, and the walk carries on under the old name, so a
renamed page keeps the history it had: a commit that removes `<old>.md` and adds `<new>.md` with the same blob is a
rename. A page deleted and created again starts a new history at the creation.

The wiki's history is linear (the web editor writes one parent per commit), so `CodeService` walks first parents from
HEAD and compares root-tree entry hashes, reading no blobs and stopping at the page's creation. `WikiPageLastEdits`
finds the newest revision of many pages in one walk. A revision's author is the commit author, linked to the account
whose address matches it (as on the commit list) and shown as the git name otherwise; its date is the author time.

Each page shows "Last edited by … on … · History (N revisions)" under its title. The history page lists the revisions
with their message, author, date and short SHA. A revision page shows the changes against the page's previous revision
(the whole file as added for the first), a notice when it is not the newest, and in a closed disclosure the Markdown
rendered as it was, through the same renderer as the page. There is no restore: copy from the rendered text into the
editor. The history routes need two path segments after `wiki`, so a page named `history` still renders at
`/wiki/history`.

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
and `.order` follow the repository. An old wiki URL redirects with the rest of the old path (`301` for a `GET`, `308`
for the `POST` and `DELETE` API calls, query and slug kept). A repo with no wiki directory yet is renamed without one.
If the new path already holds a wiki directory, or a `<new>.wiki` repo holds it as its git dir, the rename is refused
with `409`, so a repo never picks up another's wiki.

## Storage and conflicts

The wiki's disk use counts toward the owner's storage [quota](./configuration.md#quotas); a save at or over it returns
`403` (the same message as a web commit), and a successful save, delete or reorder re-measures the repository. A change
commits against the branch tip it read; if a push moved the branch meanwhile, the request returns `409` and the client
reloads and retries (`service.ErrRefMoved`, as for [pr-merge](./pr-merge.md#merge-flow)).

## Routes

| Method | Path                                        | Auth                | Description                                                                                         |
| ------ | ------------------------------------------- | ------------------- | --------------------------------------------------------------------------------------------------- |
| GET    | `/{owner}/{repo}/wiki`                      | Optional            | Redirect to `Home`                                                                                  |
| GET    | `/{owner}/{repo}/wiki/new`                  | Required, CanWrite  | New page form                                                                                       |
| GET    | `/{owner}/{repo}/wiki/{slug}`               | Optional            | A page                                                                                              |
| GET    | `/{owner}/{repo}/wiki/{slug}/edit`          | Required, CanWrite  | Edit form                                                                                           |
| GET    | `/{owner}/{repo}/wiki/{slug}/history`       | Optional            | Revisions, 30 per page (`?page=`, clamped); 404 when there are none                                 |
| GET    | `/{owner}/{repo}/wiki/{slug}/history/{sha}` | Optional            | One revision and the page as it was; `{sha}` (7–40 hex) must name a revision of this page, else 404 |
| POST   | `/api/repos/{owner}/{repo}/wiki/{slug}`     | Required, CanWrite  | Create or update: `content`, `message`, `new_slug`; 303 to the page                                 |
| POST   | `/api/repos/{owner}/{repo}/wiki/order`      | Required, CanWrite  | `order`: comma-separated slugs; 200                                                                 |
| DELETE | `/api/repos/{owner}/{repo}/wiki/{slug}`     | Required, CanManage | Delete a page; HTMX gets 200, otherwise 303 to the wiki                                             |

The `order` route sits before `{slug}`, so a page cannot be named `order` through the API.
