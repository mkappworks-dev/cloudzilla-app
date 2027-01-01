# Code Browser & Refs

## URL Patterns

| View                    | Route                                          |
| ----------------------- | ---------------------------------------------- |
| Root tree               | `/{owner}/{repo}/tree/{ref}`                   |
| Subtree                 | `/{owner}/{repo}/tree/{ref}/{path...}`         |
| Blob                    | `/{owner}/{repo}/blob/{ref}/{path...}`         |
| Blame                   | `/{owner}/{repo}/blame/{ref}/{path...}`        |
| Raw file                | `/{owner}/{repo}/raw/{ref}/{path...}`          |
| Where a name is defined | `/{owner}/{repo}/symbols/{sha}`                |
| Outline of a file       | `/{owner}/{repo}/outline/{sha}?path=`          |
| Names by a part of them | `/{owner}/{repo}/symbols/{sha}/search`         |
| Commit log              | `/{owner}/{repo}/commits/{ref}`                |
| Commit log (file scope) | `/{owner}/{repo}/commits/{ref}/{path...}`      |
| Single commit diff      | `/{owner}/{repo}/commit/{sha}`                 |
| Commit as a patch       | `/{owner}/{repo}/commit/{sha}.patch`           |
| Commit as a diff        | `/{owner}/{repo}/commit/{sha}.diff`            |
| Branches & Tags         | `/{owner}/{repo}/refs`, `…/refs/tags`          |
| Add a file (GET/POST)   | `/{owner}/{repo}/new/{ref}/{path...}`          |
| Upload files (GET/POST) | `/{owner}/{repo}/upload/{ref}/{path...}`       |
| Edit file (GET/POST)    | `/{owner}/{repo}/edit/{ref}/{path...}`         |
| Edit preview (POST)     | `/{owner}/{repo}/edit-preview/{ref}/{path...}` |
| Delete file (POST)      | `/{owner}/{repo}/delete/{ref}/{path...}`       |

`{ref}` = branch name, tag name, or commit SHA. Pagination via `?page=N` (1-indexed, 30 per page). Commit log also takes
`?q=`, a history query (see [Commit history](#commit-history)); Branches & Tags takes `?q=`, `?sort=name` and `?page=`,
20 branches a page (see [Branches](#branches)).

A ref may contain `/` (`feature/x`), so chi's one-segment `{ref}` can't tell where it ends. Handlers rejoin `{ref}` and
`*` (`routeRefPath`) and split them with `CodeService.SplitRefPath`. The longest branch or tag that ends at a segment
boundary wins. Otherwise the first segment is the ref. The new-file and upload POSTs and the archive route take the
whole tail as the ref. Raw goes through `SplitRefPath` too, so `/raw/feature/x/README.md` serves `README.md` on
`feature/x`.

A click on a name in a file, blame, commit or comparison shows where it is defined and used. The file page has an
outline. See [code-navigation](./code-navigation.md).

Git allows `#`, `?`, `%` and `'` in refs and file names, so `internal/codeurl` builds every link and redirect to a ref
or path. `codeurl.Path(owner, repo, kind, ref, path)` escapes each `/`-separated segment of the ref and path with
`url.PathEscape`, and keeps the slashes as separators. Results, `data-path` and the `cz_tree_open` cookie keep the
decoded values. Only URLs carry the escaped form.

For an incoming request, chi routes on `r.URL.RawPath` whenever Go sets it. Go sets it when the request's escaping
differs from its own: a browser leaves `'` unescaped, for example, and Go escapes it. Only then are `{ref}` and `*`
still escaped, so `routeRefPath` decodes the params only when `RawPath` is set. For `pct%2541`, chi already hands back
`pct%41`, which a second decode would turn into `pctA`.

chi isn't switched to route on the decoded path, for two reasons:

- `middleware/scope.go` splits the same `RawPath`, so an encoded `%2F` can't shift segments between the router and the
  token-target policy.
- `/releases/tag/{tagName}` relies on a tag's `%2F` staying in one segment. Release links `url.PathEscape` the whole
  tag, and `PageReleaseDetail` decodes it the same way.

The refs page's delete buttons `url.QueryEscape` the name they send.

A tree URL whose path is a file redirects (302) to its blob URL. Tree and blob pages share the file tree sidebar
(`components.FileTreeLayout`), built by `buildSidebarTree` from the requested ref and path. Folders the viewer opens
stay open: `static/file_tree.js` keeps them in the per-repo session cookie `cz_tree_open`, and the server reads it to
render them open. A folder rendered closed loads its children once from `/fragments/{owner}/{repo}/tree/{ref}/{path}`.

The filter shows each loaded item whose name matches, along with the folders above it. It derives that from the DOM
without touching `open` or the cookie. The sidebar is open on both page kinds until the viewer hides it.
`cz_tree_hidden` then keeps it hidden on both.

Pages stop at 1400px. From a 1500px window up, a button in the file's header lets the file page use the whole window.
`static/page-width.js` keeps the choice in the cookie `cz_wide`, and the server renders it as `data-wide-page` on
`<html>`, on file pages only. The header's buttons lose their names by the header's own width (`@container`), not the
window's, because Files and the outline take some of it.

---

## CodeService (`internal/service/code_service.go`)

`CodeService` reads git data directly from bare repos on disk via go-git. It holds no store itself, but has the
signature, server-commit and ref-access services.

Every method that reads a code repository takes a `RefView` (`v`): what one viewer may see of it. A hidden branch, a
missing one and a hidden SHA are all `ErrRefNotFound`. See [private branches](./private-branches.md#refview).

### Large trees

A method that goes through a whole tree does it with a `walkBudget` (`internal/service/tree_walk.go`): at most 3,000,000
entries and 256 MiB of paths, stopped with the request. The same folder at two paths counts twice. Past the limit the
method returns `ErrTreeTooLarge` and never a partial result.

A merge reads only the folders that both sides changed, so the size of the repository doesn't matter to it. Of those it
takes 500,000 entries and 64 MiB of paths. The server works on two merges at a time, checks and previews included. The
others wait, a check for at most 10 s.

What happens at the limit:

| Where                                                   | At the limit                                                                                                 |
| ------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------ |
| Commit page, Files tab, compare, New pull request       | The page loads and says so in place of the diff; the API answers 422                                         |
| `.patch`, `.diff` and zip downloads                     | 413 before the first byte. A zip that fails later breaks the connection, so it can't pass for a complete one |
| Merge, conflict editor, restack, suggestions, Sync fork | Refused with 422; the merge box says to merge with git                                                       |
| [Workflow path filters](./ci.md#path-filters)           | The filter matches, so the Workflow runs                                                                     |
| File finder and command palette                         | They search the first 2,000 files and say so                                                                 |
| Languages                                               | Not shown                                                                                                    |
| Contributor and line statistics                         | The commit counts as no lines                                                                                |

A diff holds at most 300,000 changed entries. A moved file whose content didn't change always shows as a rename. A moved
file that was also edited does only while at most 500 files were added and 500 deleted, and they hold 512 MiB or less;
past that it shows as one deleted and one added file.

### Large diffs

A diff is read and compared one file at a time (`diffBudget`).

| Limit                                                                   | Past it                                                                                              |
| ----------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------- |
| 10,000 files, 100,000 lines with the unchanged ones around them, 20 MiB | A page loads and says so in place of the diff. The API and `.patch` hold more                        |
| 512 MiB read, both sides together, or 10 s                              | The same on a page, 422 from the API, 413 for `.patch` and `.diff`; statistics count no lines        |
| One file: 20 MiB on a side, 1,000,000 lines on both together, or 5 s    | The file is listed without its lines, and the API marks it `too_large`; 413 for `.patch` and `.diff` |

Two diffs over 5,000 files, 2 MiB or 20,000 lines are read at a time. Others wait while their request lives; smaller
ones never do. A page gives its slot back before it is sent, so a slow connection doesn't hold one.

`CodeService.PullFiles` lists the files of a pull request without reading them, so the 300,000 changed entries above are
its only limit. The code owner check, code owner suggestions, the review import and the counts on the tabs use it. When
the files can't be listed, the code owner check blocks the merge.

### Last commit of an entry

`ListEntriesWithLastCommit` caches for 60s per repo ID, resolved commit and dir. A new commit is therefore always listed
fresh, and so is a new repo that takes a deleted or transferred repo's name.

"Last commit" is what `git log -1 -- <path>` names: the newest commit whose entry for the path differs from its
parents'. The walk skips any commit that matches a parent, and follows that parent alone. `LastCommitForPath` (the blob
and tree headers) agrees with it. Cloudzilla doesn't use go-git's `PathFilter` log, since that names the commit after a
merge for paths that commit left alone.

A listing resolves all its entries in one walk (`lastCommitsInDir`). A parent whose directory hash matches takes every
pending entry without a tree read. Only a differing directory is compared entry by entry. A wide directory therefore
costs one pass over the history, not one per untouched entry.

### Tags and limits

`ListRefs` gives an annotated tag the hash of its tag object. `ListRefsPeeled` peels it to the tagged commit, at two
object reads per tag. The refs page uses it because it shows both. That page's branch delete dialog names the open pull
requests that use the branch as head. It counts one in a repository the viewer can't read, but never names it.
`OpenRawBlob` answers `ErrBlobTooLarge` past its limit, and `ContextLines` `ErrDiffStale` when the file is no longer the
blob the diff showed.

### ResolveRef Priority

1. Branch: `repo.Reference(plumbing.NewBranchReferenceName(ref), true)`
2. Tag: `repo.Reference(plumbing.NewTagReferenceName(ref), true)`, peeled through annotated tags (and tags of tags) by
   `peelTag`; a tag of a tree or blob is not found
3. Raw SHA: `repo.CommitObject(plumbing.NewHash(ref))`
4. HEAD fallback (when `ref == ""`): `repo.Head()`

Returns `ErrEmptyRepo` sentinel when HEAD resolution fails (repo has no commits). Handlers return 404 on this error, the
JSON read API (`APICommits`, `APIContents`, `APICompare` in `code_service_api.go`; see
[api-reference](./api-reference.md#reading-code)) included.

A raw SHA must be the full 40 characters; an abbreviated one doesn't resolve. The `Ref` on result types is therefore the
full SHA, and every URL is built from it. Only displayed text shortens it, through `components.RefLabel`.

### Commit authors

The commit and blame pages show a commit's author as the account username, linked to the profile, with the address in a
tooltip. `UserService.ResolveCommitAuthors` maps addresses to usernames through the same lookup a push uses: the noreply
address first, then a verified account email. An address that matches no account shows the git name, unlinked. A blob
and its blame count the same lines: the newline that ends the last line doesn't start another.

---

## Commit history

`/commits/{ref}` takes one `q` string, parsed by `internal/commitquery`. It uses the `listquery` grammar: `key:value`
tokens and double-quoted values. The last of a repeated key wins, and a token that is no valid qualifier stays free
text:

| Qualifier          | Matches                                                                                      |
| ------------------ | -------------------------------------------------------------------------------------------- |
| `author:daisy`     | a case-insensitive substring of the git author's name or email (no username mapping)         |
| `since:2026-03-01` | author date at or after the start of that UTC day                                            |
| `until:2026-03-31` | author date up to the end of that UTC day, so `since:X until:X` is the one day X             |
| `merges:only`      | commits with two or more parents; `merges:hide` drops them                                   |
| free text          | every word (or `"quoted phrase"`) appears in the whole message, any case (no regex, no SHAs) |

These stay free text, which is one more word that must appear: a `since:`/`until:` that isn't a `YYYY-MM-DD` date, a
`merges:` other than `only` or `hide`, and a lone `author:`. `since:march lockfile` therefore finds messages holding
both. The page says so above the chips (`Query.Invalid`).

The Author, Date and Merges popovers are GET forms that send the rest of the query as `q` plus their own fields
(`author`, `since`, `until`, `merges`). `PageCommits` merges those into `q` and redirects (303) to the canonical `?q=`.
The page therefore works without JavaScript, and every view has one address. A blank field clears its qualifier.

The whole page uses UTC days: the filter, the day headings and the row times. The row times carry
`data-local-time="fixed"`, so `static/local-time.js` doesn't change them.

With no `q` the page keeps `GetCommits`. With one it calls `FilterCommits`, which walks in committer-time order from the
tip like `GetCommits`. For each commit it applies `until` (skip newer), `since`, `merges`, author, then message. Paging
counts matches, and every page scans from the tip. The scan stops at the first of these:

- the page's last match, plus one, to know there is a next page
- `HistoryScanCap` (10,000) commits examined
- 1.5 s

The last two set `Truncated`. The page then says "Searched the latest 10,000 commits" (the real count) instead of
showing an unexplained short or empty list.

`since:` ends the walk after a run of `rangeWalkSlop` commits whose committer date is before it. The walk can reach a
rebased run, authored long ago, before it reaches newer work. Stopping on author dates would therefore end too early. On
a 100k-commit history, the benchmark put the capped scan at ~0.3-0.6 s and ~136 MB, the same as `GetCommits` at that
depth.

A row with two or more parents shows a `Merge` badge (tooltip "Merged <short second parent>") and "merged <second
parent>" in its meta line, with or without a filter. `/commits/{ref}/{path...}` still ignores the path, filtered or not.

## Editing and Deleting Files

Writers edit, rename and delete files from the browser. Each is one commit onto the branch, with the same author as New
file's commits (`UserService.CommitAuthor`, so the keep-email-private setting applies).

- **Where:** the blob page shows Edit for a text file of at most 1 MiB, and Delete for any file or symlink. It shows
  them only on a branch (not a tag or commit SHA), to a viewer with `CanWrite`, on a repo that isn't archived. The
  routes refuse the same cases:
  - `404` for an unreadable repo, a ref that isn't a branch, or a path that isn't a file. Deleting a folder or submodule
    is also `404`.
  - `403` for a non-writer or an archived repo.
  - `422` when the editor can't open the file: it is binary, a symlink or over 1 MiB, or a textarea would change its
    text. The last case is text that isn't UTF-8, or has a CR outside a CRLF (`service.IsEditableText`).
- **Protected branches:** the server refuses New file, edit, rename and delete with 422 on a branch whose rule has
  `require_pull_request` (`BranchProtectionService.CheckWebCommit`). The edit page re-renders with the user's text kept.
  The check runs on submit, not when the page opens, but the edit page also runs it to disable its direct choice. Admins
  aren't exempt. The change goes in on another branch and merges as a pull request, which the edit page's new-branch
  choice does for an edit. See [api-reference](./api-reference.md#branch-protections).
- **Push rules** ([repo-rules](./repo-rules.md)) apply to every one of these commits, on a new branch too. A refusal is
  a 422 with the text kept. The pages show the message pattern under the commit message. The edit page of a protected
  path the viewer may not change says so and disables the commit.
- **Stale saves:** the edit page and the delete dialog carry the blob SHA they loaded. `CodeService.EditFile` and
  `DeleteFile` refuse with `ErrFileChanged` (409) unless the path on the branch still holds that blob. Otherwise they
  commit onto the current tip, so a commit to another file doesn't block them. `gitref.Move` still turns a push during
  the write into `ErrRefMoved` (409). Neither creates a branch, which `CommitFile` does for an empty repo.
- **Edit page** (`PageEditFile` / `SubmitEditFile`): changing the path renames the file and keeps its mode. It creates
  the folders it needs and removes the ones it empties. A target that holds anything is `ErrPathCollision` (409). An
  edit that changes neither path nor content is `ErrFileUnchanged` (422). An untouched path field is never cleaned, so a
  pushed name like `a\b.txt` isn't renamed by an edit. A refusal re-renders the page at its status, with the user's
  path, content and message kept. For a stale save, see edit conflict recovery below. The textarea renders
  `"\n" + content` because the HTML parser drops a newline right after `<textarea>`.
- **Edit preview** (`EditPreview`): the edit page has Edit and Preview changes tabs (`role="tablist"`, arrow keys,
  Home/End). Both panes are in one form, so the textarea, path and message survive a tab switch. On every click, Preview
  posts the form with htmx to `POST /{owner}/{repo}/edit-preview/{ref}/*` and swaps in `fragments.EditPreview`.
  - It shows `fragments.FileDiff` of the file on the branch against the submitted content. That is the same card the
    commit page renders. It takes a `service.FileDiff`, so other pages can reuse it.
  - After a rename, the card's header reads `old → new`. A rename with no content change shows a "Rename a → b" line
    instead.
  - An identical path and content shows "No changes to commit." with the message the submit would give.

  The route has the edit page's refusals and `MaxEditFileBodyBytes`, and answers them as JSON `{"error"}` (a toast).
  They are 403, 404, 413 over 1 MiB, and 422 for a file the editor can't open or an invalid new path. The route commits
  nothing, runs no branch protection check and ignores `blob_sha`. Only the submit reports staleness. The diff is plain,
  not syntax-highlighted.

- **Edit conflict recovery** (`recoverEdit`, `internal/textmerge`): a save is stale on `ErrFileChanged`, or when the
  path is gone from the branch. The page then re-renders at 409 with the user's text, path and message kept. `blob_sha`
  moves to the current blob, and `upstream_sha` is set to the blob the user opened.
  - **Merge:** when the opened and current blobs are both editable text, `textmerge.Merge` runs a line-based three-way
    merge. The base is the opened blob, ours is the textarea and theirs is the current file, all with LF breaks. The
    result goes in the textarea. `fragments.FileDiff` shows opened blob → current blob above the form.
  - **Conflicts:** changes that touch or overlap and differ become `<<<<<<< your changes` / `=======` /
    `>>>>>>> <branch> (current)` blocks, as in Git. The notice counts them.
  - **No merge:** a file deleted or moved on the branch shows its message and the user's text, with no merge and no
    diff. A binary, non-UTF-8, oversized or unreadable side skips the merge with a notice.
  - **Line endings:** the line-ending rule below still decides what is committed, so a merge never changes a file's
    convention.
  - **Markers left in the text:** `SubmitEditFile` refuses while the text holds either label line (422, same page). It
    puts a `FieldError` on the contents field, and `field-validation.js` moves focus there. This check runs before the
    stale check. The `=======` divider is not a marker, so a file that contains it commits. On that 422 the form's
    `upstream_sha` brings the upstream diff back.
  - **Resubmitting** the resolved text with the new `blob_sha` commits on the current tip.
- **Commit target** (`EditFileOnNewBranch`): the commit section is a radio choice, `target=direct` (default) or
  `target=branch`. It has an editable `new_branch` prefilled `<username>-patch-N` (`CodeService.FreeBranchName`, the
  first free N), which is also sent back as `suggested_branch`.
  - **What `branch` does:** it creates the branch at the current tip of the edited branch and commits the edit onto it
    in one operation. This is a `gitref.Move` from the zero hash, so a name taken during the write is `ErrBranchExists`
    (409). It then runs `PushService.AfterWebCommit` on the new branch and redirects (303) to
    `/{owner}/{repo}/pulls/new?head=<new>&base=<edited branch>`. It doesn't create the PR.
  - **Order:** the stale-save check, marker check and conflict flow run first for both choices, so a stale save creates
    no branch.
  - **Names:** if a `new_branch` equal to `suggested_branch` is taken, it gets the next free counter. These are 422 with
    `FieldError` on the name field: any other taken name, an invalid one (`gitref.ValidateBranchName`), and one a
    `require_pull_request` rule matches.
  - **Protected branch:** when the branch's rule requires a pull request, the direct choice is disabled with the rule's
    message, and the new branch choice is preselected. A forged `direct` is still refused with 422 as under Protected
    branches.
  - **Text:** the submit button reads "Propose changes" for the branch choice. The line beside it (`commitTargetNote`,
    on New file and Upload files too) says where the commit goes. The heading says only what the page is based on.
- **Add a file** (`SubmitNewFile`) commits typed contents only, with two tabs, Create new file and Preview changes, at
  full width. It offers the same choice through the shared `commitTargetFields` (`CodeService.CommitFileOnNewBranch`),
  and the button reads "Propose new file". An empty repository hides the choice, since there is no branch to start one
  from and the first commit creates the branch. An old `/new/{ref}#upload` link redirects to the upload page.
- **Upload files** (`PageUpload` / `SubmitUpload`, `GET`/`POST /{owner}/{repo}/upload/{ref}[/{dir...}]`) opens from the
  Add file menu.
  - **Destination:** the path field is always a destination folder: blank or `/` for the root, with the `{dir}`
    prefilled. Each file goes to `<folder>/<its relative path>`, so a chosen or dropped folder keeps its layout.
  - **Replacing:** a file already on the branch is replaced. The list marks it "Replaces existing" and counts them, from
    `UploadCheck` (`POST /{owner}/{repo}/upload-check/{ref}` with `{"paths"}`, answering `{"replaced"}`). The page asks
    again when the files or the folder change. A failed check says so in the count line and doesn't block the commit.
  - **Form:** `static/upload-files.js` keeps the list (destination, size, Remove), then hands the files to the form's
    `file` input. It adds one `file_path` field for each, before the files, because a multipart file name loses its
    folders. The form posts natively. Without the script, the plain `multiple` input sends bare names. The server pairs
    the i-th `file_path` with the i-th file and refuses (400) a count that differs.
  - **Limits:** 25 MB a file, and 100 files and 100 MB a commit (`service.MaxUpload*`). The client checks them first,
    and the server stops reading at the first one broken (413).
  - **Streaming:** the route is a streamed upload (`middleware.IsStreamedUpload`), so the global form cap and the CSRF
    form parse skip it. CSRF reads only the token the layout prepends as the first part (or the header). The route's own
    `MaxUploadBodyBytes` caps the body. The server writes each file to a temp file, so memory holds one at a time.
  - **All or nothing:** one refusal stops the whole batch.
    - Every path goes through `CleanFilePath`, which refuses `.git`, `..` and empty segments.
    - `service.CleanUploadPaths` refuses duplicates and a file/folder clash in the batch.
    - The server refuses every path that is a folder on the branch where the batch puts a file, or a file where it puts
      a folder. It names them all, and checks before it reads any file.
    - Push protection scans every file and lists each one holding a secret.
    - Branch protection, quota, archived and mirror checks run once. `CodeService.CommitFiles` (or
      `CommitFilesOnNewBranch`) then makes one commit.
  - **After a refusal:** the page re-renders at its status with the folder, message and target kept. One alert names the
    failing paths and the chosen names to pick again. Those fields, and the `file_path` list, come before the file input
    in the form's DOM, so a batch refused during the read still carries them. CSS `order` shows the commit card after
    the files. Without JavaScript, the list names the files up to the refused one and adds "and any files chosen after
    them".
  - **After a commit:** the message defaults to "Add <name>" or "Add N files". One file redirects to its blob, and
    several to the folder's tree. The new-branch choice ("Propose N files") redirects to the pull request form.
- **Line endings:** a browser submits textarea line breaks as CRLF. `textareaText` turns them back into LF, or keeps
  CRLF when the original file used CRLF on every line. New file's textarea goes through it too. Uploads are committed
  byte for byte. Content over 1 MiB after that is refused with 413, and `MaxEditFileBodyBytes` leaves room for CRLF
  doubling. CSRF parses a browser's form under the global cap before the route runs, so `SubmitEditFile` also refuses a
  larger `Content-Length` before reading the form.
- **Delete dialog:** it posts with htmx to `DeleteFile`, which removes the folders the deletion empties. The answer is
  an `HX-Redirect` to the nearest folder left (or the branch's root tree). Refusals come back as JSON `{"error"}`, which
  `ConfirmDialog` shows as a toast.
- **After a web commit** (New file, Upload files, edit, rename, delete, the profile README editor, an applied
  suggestion): the commit returns the `RefUpdate` it made. Its handler passes that to `PushService.AfterWebCommit`, so
  it runs everything a push does. See [git-transport](./git-transport.md#after-a-push). A refused commit runs nothing.
  PR merges and wiki edits don't run these push side effects.
- **Push protection:** New file, Upload files and edit run it first (`PushScanService.CheckWebContent`, the policy and
  text of a push). A blocking key is a 422 in the form's alert with the text kept. A delete, or a rename that leaves the
  text as it was, scans nothing. See [git-transport](./git-transport.md).
- **Other rules:** branch rules that forbid direct commits and push rules apply. `block_force_push` can't trigger on a
  fast-forward.

---

## Markdown files

A `.md` (or `.markdown`, `.mdown`, `.mkd`) blob that isn't binary or an LFS pointer opens on a rendered Preview. The
file header has a Preview/Code switch. `?plain=1` or a line anchor (`#L12`) opens the Code view.
`markdown.RenderRepoFile` renders the blob's lines. A relative link or image resolves from the file's folder, and a
leading `/` from the repository root. Neither climbs above the root.

`RenderRepoFile`, which also renders the README on the repo and package pages, keeps these HTML tags and attributes:

| Tags       | Attributes                                                           |
| ---------- | -------------------------------------------------------------------- |
| `a`        | `href`, `title`                                                      |
| `img`      | `src`, `srcset`, `sizes`, `alt`, `title`, `width`, `height`, `align` |
| `picture`  | none                                                                 |
| `source`   | `srcset`, `sizes`, `media`, `type`                                   |
| `p`, `div` | `align`                                                              |
| `h1`–`h6`  | `align`                                                              |
| `br`       | none                                                                 |

The renderer drops any other tag and keeps its text. The exceptions are `script`, `style`, `iframe`, `noscript`,
`textarea`, `title` and the like. In an HTML block, these are dropped with their content. Inside a line of Markdown,
their text stays, as plain text. `href`, `src` and every `srcset` candidate resolve as Markdown links and images do. An
absolute URL must be `http`, `https` or `mailto`, and the renderer removes anything else. It then parses the document
and writes it back out, so an unclosed or stray tag can't reach the page around it. It drops all HTML nested deeper than
512 elements.

A `<source media="(prefers-color-scheme: …)">` follows the theme picked in the app, not the system's. The layout's theme
script rewrites the query.

Every other renderer in `internal/markdown` (comments, issues, wiki, releases, gists, profile and organization READMEs)
drops all raw HTML.

---

## Images

A binary `.png`, `.jpg`, `.jpeg`, `.gif`, `.webp`, `.avif`, `.bmp` or `.ico` blob shows as an `<img>` of its raw URL
(`BlobData.IsImage`). An `.svg` opens on the image with the Preview/Code switch Markdown files have. A linked LFS image
shows above its object id. An image over the 25 MB raw limit shows the binary notice, or the plain LFS card, instead.

---

## Issue and pull request templates

`CodeService` reads these from the default branch, every name matched in any case:

- `GetIssueTemplates`: each `.github/ISSUE_TEMPLATE/*.md`, else `.github/ISSUE_TEMPLATE.md`. Front matter `name`,
  `about`, `title`, `labels` and `assignees` presets `/issues/new`; with templates, that page opens on a chooser.
  Switching template on the form reloads it, so `issue-new.js` asks first once the form was edited. YAML issue forms
  (`*.yml` other than `config.yml`) are not read.
- `GetIssueTemplateConfig`: `.github/ISSUE_TEMPLATE/config.yml`. A missing, malformed or over-64 KiB file reads as blank
  issues on and no links.
  - `blank_issues_enabled: false` drops Blank issue from the chooser and sends `?blank=1` back to it, but only while
    templates exist. `POST /issues/new` and the JSON API still take a blank issue.
  - Each `contact_links` entry (`name`, `url`, `about`) is a card under "Other ways to get help" that opens in a new
    tab. An entry without a name or an `http(s)` URL is dropped.
- `GetPRTemplate`: `pull_request_template.md` in `.github/`, the root, `docs/`, `.gitea/` or `.forgejo/`, the first
  found.

---

## Raw Files

`RawFile` streams a file through `OpenRawBlob`. A viewer who can't read the repo gets the same 404 as for a missing
repo. An image is served with its own type, chosen by extension (`imageContentTypes`). An image that isn't an `.svg`
must also be binary. Any other file is served as `text/plain; charset=utf-8`. If the blob page would call it binary (a
NUL byte in the first 8000), it is served as `application/octet-stream` instead. Every raw response carries
`X-Content-Type-Options: nosniff` and `Content-Security-Policy: default-src 'none'; sandbox`. An uploaded `.html` or
`.svg` therefore can't run script on the forge's origin. Files over 25 MB get a 403 telling the user to clone instead,
because go-git inflates a packed blob whole before the first byte can be read.

---

## Commit page

The header has two lines of details. The first has the author, the date and the signature, with Download on the right.
The second has the full hash, the parents and a button for the checks, such as "1 of 3 checks failed". The button opens
the list of checks. A commit without checks has no button.

An inline script cuts a commit message body to five lines and adds **Show more**. It leaves a body alone when that would
hide fewer than two lines. Without JavaScript the body is whole.

### Git note

The page shows the commit's [Git note](https://git-scm.com/docs/git-notes) in a card of its own, below the title. Push
notes with `git push origin refs/notes/commits`. `CodeService.GetVerifiedCommit` reads the note at the tip of that ref.

- **Who can write one:** anyone who can push. The card says so, and that the commit's signature doesn't cover it.
- **Text only:** a note is never rendered as Markdown, and a note that holds a NUL byte shows "This note is binary."
- **Limits:** the page shows the first 64 KiB, cut between lines where it can. It reads no note over 8 MiB, and no note
  behind folders over 8 MiB together. Git splits a large folder of notes by itself.
- **Private branches:** a commit that the viewer can't see answers 404 before any note is read.
- A note that can't be read is logged, and the page shows without it.

Not supported: writing notes on the web, other refs under `refs/notes/`, and notes in the commit list, `.patch` or the
API. Imports and mirrors copy branches and tags only, so they leave notes out.

## Diffs of many files

The commit page, the [compare page](./pr-merge.md#the-compare-page) and a pull request's Files tab draw their diffs with
the same parts, in `pages/diff_view.templ`. `view.DiffPage` is their view-model. Its `Pull` field is set on the Files
tab only, and adds what needs a pull request: conversations, the menu of changes and the marks kept on the server.
[pr-merge](./pr-merge.md#the-side-panel) describes those.

`static/diff-view.js` runs the shared controls. `static/pull-files.js` adds the pull request's own, and hears of the
shared ones through `diff-view:` events. The wiki, the edit page and the edit preview show one file without controls, as
a plain `fragments.FileDiff` card.

### Controls

- **File panel:** a list or a tree of the files. From the `lg` breakpoint it is a sticky column beside the diffs. On
  narrower screens it is folded above them. "Find a file" shows past ten files.
- **View menu:** Unified or Split, Full width, Single file, Wrap lines, Hide whitespace, and Collapse all.
- **Hide whitespace** hides the pairs of lines that differ only in leading or trailing space. It leaves a jump in the
  line numbers. It isn't remembered.

`localStorage` keeps the choices. An inline script at the top of `#diff-root` applies the layout before the first paint.

| Key                                    | Holds                     | Shared by                    | Without a choice              |
| -------------------------------------- | ------------------------- | ---------------------------- | ----------------------------- |
| `cz:diff-view`                         | Unified or Split          | Every page                   | Split; unified below 48rem    |
| `cz:pr-files:wrap`, `cz:pr-files:wide` | Wrapping and full width   | Every page                   | Wrapped below 40rem; not wide |
| `cz:pr-files:layout`                   | List or tree of the files | Every page                   | List                          |
| `cz:pr-files:single`                   | Single file               | Files tab                    | On                            |
| `cz:diff-files:single`                 | Single file               | Commit page and compare page | Off                           |

Without JavaScript every file is open and unified, and there are no Viewed boxes.

### File cards

Each card is a `#diff-<index>` section. Its header has the caret, the path, a rename as `old → new`, `+n −n`, "binary"
or "too large", **View file** and the Viewed box. View file opens the file at the diff's new commit, in the fork for a
fork's head. A deleted file and a submodule have no such link.

On the Files tab, View file opens the head branch instead, and a pull request from a fork has no link. The header there
shows the new path only, and nothing for a binary file.

A mode-only change has no flag of its own on `FileDiff` and reads as a modification with `+0 −0`.

A file with more than `view.LargeDiffLines` (400) added plus deleted lines starts collapsed. Its header says "Large
diff". So does a file that [`.gitattributes`](#gitattributes) marks, with a "Generated" or "Diff off" badge instead.
`DiffPage.StartsCollapsed` decides this. Binary and empty diffs never collapse. The diff is still in the page, so
opening it needs no request. A link to `#diff-N`, in the panel or in the address, opens its file.

An added or deleted file stays one column in the split layout.

### Hidden lines

Unchanged lines that a diff leaves out are behind an expander row, above the first hunk, between hunks and below the
last. Each button shows up to 20 lines or the whole gap. An added, deleted, binary or empty file has no expanders.

On the commit page, the compare page and the New pull request preview, an expander asks
`GET /fragments/{owner}/{repo}/commit/{sha}/expand`. The Files tab asks its pull request's own route.

- **The commit is a full SHA**, never a branch. An expander therefore keeps working after a push and shows no later
  version's lines.
- **The highlighting** follows the language that the diff took from `.gitattributes`. The request names it.
- **The file must still match.** The request names the path and its blob hash, and a wrong hash is a `409`.
- **Access:** the commit is read through the viewer's `RefView`. A hidden commit, a missing commit and a missing path
  answer the same `404`.
- **A fork's head** asks the fork's own route, so the fork's access decides. The base repository never answers for an
  object it doesn't hold.
- **Limits:** a file over `maxDiffFileBytes` is refused before it is read, and one over `smallDiffBytes` waits for a
  diff slot. One request shows at most 100,000 lines. The commit route takes 120 requests a minute from a person, or
  from an address when signed out. The file and slot limits apply to the pull request's route too.

### Viewed marks outside a pull request

On the commit page and the compare page, the marks are in the browser, for signed-in and signed-out readers alike. No
server table holds them. With storage blocked they work for the visit. The Files tab keeps its marks
[on the server](./pr-merge.md#viewed-files), and the two never mix.

- **Commit:** `cz:commit-viewed:<full sha>` is a JSON array of `components.DiffPathLabel` paths. A commit never changes,
  so there is no "Changed since you viewed".
- **Comparison:** `cz:compare-viewed` holds the 50 comparisons used last, the newest first. Each is named after both
  repositories and both branches, and stores the old and the new blob of every viewed path. When a push changes either
  blob, the file gets the "Changed since you viewed" pill. It is open again, unless it starts collapsed. A submodule has
  no blob, so a comparison gives it no Viewed box.

## Commit patches

The commit page's Download menu links `/{owner}/{repo}/commit/{sha}.patch` and `.diff`, served by `RawCommitPatch` from
`CodeService.WriteCommitPatch`. Both are the commit's first-parent diff, as the page shows it. A merge commit is
compared with its first parent, and a root commit with the empty tree (every file added). The diff is go-git's
`object.Patch.Encode`, with renames detected.

- `.patch` wraps the diff in the `git format-patch` mail shape: `From <sha> Mon Sep 17 00:00:00 2001`, `From:`, `Date:`,
  `Subject: [PATCH] …`, the body, `---`, a diffstat, the diff, `-- `. When the author or message isn't ASCII, it uses
  RFC 2047 headers and a MIME `Content-Type`. `git am` therefore recreates the author, date and message.
- `.diff` is the diff alone, for `git apply`.

A binary file is a `Binary files a/x and b/x differ` line, not a `GIT binary patch`. A patch that touches one is
therefore only for reading: `git apply` refuses it.

The routes need a full 40-character SHA and read access. An abbreviated, unknown or non-commit hash is a 404, as on the
commit page. A viewer without read access gets the same 404.

The response is `text/plain; charset=utf-8`, an `attachment` named `<repo>-<short sha>.patch` (or `.diff`), with the raw
files' `nosniff` and sandbox CSP. The server sets the headers only once the patch is written, so a 404 carries none of
them. A download counts against the `archive` rate-limit resource and lifts the server's read and write deadlines, as
the zip does.

A commit whose changed blobs add up to more than 50 MB is refused with a 413. The sum counts both sides and is read from
the object headers before any diffing. Every file is compared once before the first byte, for the diffstat and the
[limits](#large-diffs), and again as the patch streams to the response.

---

## Branch & Tag Management

The Refs page has two tabs, each its own URL: Branches (`/{owner}/{repo}/refs`) and Tags (`/{owner}/{repo}/refs/tags`).
Both page at 20 rows. Authenticated users with write access create a branch or tag from the button beside the title,
which follows the tab, and delete them per row. Old links still work: `/refs?tq=…` redirects to the Tags tab, and a
script on the Branches tab sends `/refs#tags` there.

**Permission rules:**

- Public repos: refs page always visible (read-only for unauthenticated)
- Write access required for create/delete; default branch delete is blocked (button hidden)
- Deleting a branch whose protection rule has `block_force_push` is refused with 422; the button stays, and the refusal
  shows as an error toast
- A refused create from a dialog (a bad name, a branch rule) shows inside the dialog through `renderFormError`; the JSON
  API still answers 422

**API endpoints** (all require `authMW`):

| Method | Path                                           | Description                                |
| ------ | ---------------------------------------------- | ------------------------------------------ |
| POST   | `/api/v1/repos/{owner}/{repo}/branches`        | Create branch (`name`, `from` form fields) |
| DELETE | `/api/v1/repos/{owner}/{repo}/branches?name=…` | Delete branch                              |
| POST   | `/api/v1/repos/{owner}/{repo}/tags`            | Create tag (`name`, `from` form fields)    |
| DELETE | `/api/v1/repos/{owner}/{repo}/tags?name=…`     | Delete tag                                 |

`CreateBranch`, `CreateTag` and `CommitFile` (when it creates a branch) refuse a name `git check-ref-format` rejects,
with `gitref.ErrInvalidName`. The create endpoints answer 422. Examples of what makes a name invalid:

- `..`, a space, any of `~^:?*[\`, or `@{`
- a part that starts with `.` or ends in `.lock`
- a trailing `.`
- for branches, a leading `-`, or the name `HEAD`

go-git alone would store such a name, and a git client could then fail to clone or fetch. Releases create their tag
through `CreateTag`, so the same check backs them.

HTMX responses swap `BranchesList` into `#branches-list` or `TagsList` into `#tags-list`, and update that tab's count
out of band.

### Branches

`CodeService.ListBranchPage` filters, sorts and pages the branches, then reads only the page's rows:

- **Query parameters**, all plain GETs. The default branch is pinned first whenever it matches.
  - `q`: a case-insensitive substring of the name.
  - `sort`: `name`. Anything else is by last commit, newest first, with ties by name.
  - `page`: 20 a page. A page past the end shows the last.
- **A row** shows the tip commit's subject (a link to the commit), author and relative time. On the right it shows the
  branch's divergence from the default branch: `3 ahead · 12 behind`, `Up to date`, `Default branch` on the default row,
  or `No shared history`.
- **Sorting by date** reads each matching branch's tip commit and caches it by tip hash. A repository with 1,000
  branches therefore costs one object read per branch, once.
- **Divergence** (`CodeService.divergence`) is one walk from both tips, run only for the page's rows. It counts as
  `git rev-list --left-right --count base...tip` does.
  - **Cap:** the walk stops once either side has visited more than `DivergenceLimit` (2,000) commits of its own. The row
    then reads `2,000+` on that side. It leaves out a side it counted nothing on, since the walk may not have reached
    it. History made within one second never settles and always ends at the cap.
  - **No shared history:** a capped walk can't tell this apart, so the label appears only when both histories fit within
    the cap.
  - **Cache:** results are cached by the pair of tip hashes alone, with no repository ID and no TTL, because a commit
    hash fixes its ancestry. The cache is bounded by entry count.

  A worst-case page of 20 capped rows costs about 1.5 s cold on a 100k-commit repository.

- **Create and delete** re-render `#branches-list` for the `q`, `sort` and `page` the page sends (`hx-vals` on the New
  branch form, the query string on Delete). Cleaning up a filtered list therefore keeps its place. Deleting the last row
  of the last page shows the page before it.

### Tags

Newest first. `q` filters by a case-insensitive substring of the name, and `page` works as it does for branches.
Creating or deleting a tag keeps both. The tab counts are totals, so a search doesn't change them. Below `md` a row's
History and Delete are in a "More" menu.

The repo home, tree, blob and blame pages share a branch/tag picker (`components.RefPicker`). It lists every ref from
`ListRefs`, the default branch first, and checks the one being viewed. A commit URL has no row to check, so the button
alone names it. On tree, blob and blame, each item opens the same path on that ref, so a path missing there is a 404. On
the repo home, the default branch opens the home page and other refs open their tree. The commits page's ref badge links
to `/{owner}/{repo}/refs` (via `RefsURL` on `CommitsData`).

Below `lg` the repo home's sidebar follows the whole README. A summary row above the branch row (`repoSummaryStrip`)
therefore repeats the latest release, the top three languages and the contributor count, with jumps to their sections.
Below `sm` the commit count is beside the branch and tag counts, which leaves the latest-commit row to the author, hash
and age.

### Languages

The language bar counts the bytes of each language at the tip of the default branch, by file extension. Markdown, data
and configuration files don't count, and neither do `node_modules/`, `vendor/`, `dist/`, `build/` and `target/`.
[`.gitattributes`](#gitattributes) changes that. The result is cached by commit, so a new commit is counted afresh. A
push stores the main language, which repository cards show.

## .gitattributes

`internal/gitattributes` reads the `.gitattributes` files of a commit, in every folder. It follows Git's rules: a deeper
file wins over a shallower one, and a later line over an earlier one. Macros from the root's file and the built-in
`binary` work.

| Attribute                      | Language bar                                                | Diffs                                     |
| ------------------------------ | ----------------------------------------------------------- | ----------------------------------------- |
| `linguist-generated`           | The file doesn't count                                      | The file starts collapsed, as "Generated" |
| `linguist-vendored`            | The file doesn't count. `-linguist-vendored` makes it count | No effect                                 |
| `linguist-language=<language>` | The file counts as that language                            | Picks the highlighting                    |
| `-diff`, `binary`              | No effect                                                   | The file starts collapsed, as "Diff off"  |

- **Which commit:** a pull request or comparison uses the merge base, which its diff starts from. So a pull request
  can't mark its own files. The commit page uses the commit itself, and the language bar the commit it counts.
- **Nothing is hidden:** a collapsed file opens to its whole diff. Its lines count, and take comments. On the Files tab
  it starts open while it has an unresolved conversation, or one on lines that the view doesn't show.
- **What ignores attributes:** `.patch` and `.diff`, merges, code owners, secret scanning and push rules. They see every
  change.
- **Language names:** the language bar takes the languages that it counts by extension, and Bash, Dart, Elixir, Haskell,
  Lua, PLpgSQL, Scala and Vue, in any case. `SCSS` counts as Sass. It ignores any other name.
- **Limits:** a file over 512 KiB and a line over 2,048 bytes are ignored. One diff or count takes 10,000 rules, 50,000
  attributes and a limited amount of work. Past any of these, no file is marked, so nothing starts collapsed.
- **After the upgrade to v0.15.0**, a repository card keeps its old main language until the next push.

Not supported:

- the attributes `linguist-documentation`, `linguist-detectable`, `diff=<driver>`, `merge`, `text` and `eol`
- any attribute on the file page, in code navigation, in contributor statistics, or in the code shown with a comment on
  Conversation

## Insights

Pulse covers one period: the last five calendar weeks in UTC, from `service.WeekWindowStart` to now. Its totals, weekly
charts and top contributors all count from that Monday, and each names the dates. A card's total is therefore the sum of
its chart. The Contributors page covers the whole history. Its sparklines share one scale, the busiest week of any
contributor (`Sparkline`'s `peak`), so lines of equal height mean equal counts.

Pulse, Contributors and the repo home's commit count, contributors and heatmap read the default branch's Git history. An
imported or mirrored repository therefore shows all of it. `RepoService.Contributors` and `CodeService.history` read it,
cached per head commit. `Co-authored-by` trailers count as contributors. People are told apart by email address, and
someone without an account here appears by their name in Git. Line totals need a diff per commit. The page appears first
and then fills them in. Above 50,000 commits, it leaves them out. Files over 1 MiB don't count. Stored stats serve
profiles and reviewer suggestions.

## Syntax highlighting

`internal/highlight` runs Chroma on the server and emits `<span class="hl-<token>">` with no inline colors.
`cmd/server/frontend/static/code-themes.css` holds every catalog theme, scoped by `html.dark[data-code-dark="…"]` or
`html.light[data-code-light="…"]`. It repeats them under `prefers-color-scheme` for an `<html>` with neither class. The
head script sets one before paint, so only a page without JavaScript reads the system theme. The layout writes the
viewer's saved pair (Settings → Appearance, `users.code_theme_light/dark`) onto `<html>`. The site's light/dark toggle
therefore switches code themes with no script. Code containers carry the `hl` class for the theme's background.

Generation enforces WCAG AA. A token colour fails when it is under 4.5:1 against its background, or against that
background under a diff row's add or delete tint. `highlight.readable` then changes its lightness only, keeping its hue,
until it passes. Many catalog themes ship comments and keywords well under that (Solarized Light's keywords are 3:1).
GitHub Dark, the default dark theme, draws on the site background in place of its blue-black.
`TestStylesheet_TokensMeetAAOnTheirBackground` checks every emitted colour.

- **Where:** `GetBlob` and `GetBlame` fill `CodeLine.HTML`/`BlameLine.HTML`. The gist page and `internal/markdown`
  (fenced blocks in a known language) call `highlight.BlockWithin` against a per-page or per-document `Budget`. Diffs
  are highlighted only when a page calls `CodeService.HighlightDiffs`.
- **Diffs** highlight both sides' whole blobs and map lines by number, because a hunk can start inside a block comment.
  A line gets HTML only when the blob's line equals `DiffLine.Content`; anything else renders plain.
- **Caps:** anything past a cap renders plain.

  | What                               | Cap              |
  | ---------------------------------- | ---------------- |
  | one source                         | 512 KiB          |
  | one call                           | 500 ms           |
  | a diff page                        | 4 MiB / 2 s      |
  | Markdown, per rendered document    | 256 KiB / 250 ms |
  | Markdown, per HTTP request as well | 1 MiB / 1 s      |
  | a gist page                        | 1 MiB / 1 s      |
  - **Request budget:** `middleware.HighlightBudget` creates it, and the context carries it (`highlight.WithBudget` /
    `highlight.BudgetFrom`). Handlers render with `markdown.RenderCtx(r.Context(), src)`, which charges each fence to
    both its document's budget (`Budget.Sub`) and the request's. An issue, PR or discussion with many comments therefore
    can't multiply the per-document cap. The clock starts when the request does, and those pages render the top body
    before the comments, so it is highlighted first.
  - **`Budget`** is safe for concurrent use. `markdown.Render` (no context) keeps only the per-document cap.
  - **Deadline:** it is checked between tokens. A call also gives up after 1,000 empty tokens in a row (Jungle and
    JSONata emit them forever on input like `{`).
  - **Lexers** are picked by filename, plus shell shebang sniffing for extensionless scripts.

- **Always plain:** Svelte, ERB, PHTML, YAML+Jinja and Go HTML Template, including as Markdown fences or other nested
  blocks. chroma's delegating lexers tokenise the whole input before returning the first token, so no deadline can stop
  them (a 256 KiB Svelte file took 4 s). At init, `highlight` replaces every delegating lexer in chroma's global
  registry with a plain stand-in. It replaces them there because nested lookups (`Using`, `UsingByGroup`, `lexers.Get`)
  resolve through that registry too. `TestLexers_EveryRegisteredLexerReturnsPromptly` runs every registered lexer over
  adversarial input. Use a stand-in for any lexer it catches.
- **Themes:** the catalog is `highlight.Themes`. After changing it, run `make generate-code-themes`; a test fails while
  the committed CSS is stale. Stored IDs outside the catalog read back as the defaults (`github` / `github-dark`).
  `highlight.PlainTheme` (`plain`) is offered in both modes and has no CSS rules, so code keeps the site's own text and
  background colours. Settings → Appearance picks themes with `components.SelectMenu`, showing `highlight.Swatch`
  colours beside each name.
