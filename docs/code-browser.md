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
`*` (`routeRefPath`) and split them with `CodeService.SplitRefPath`: the longest branch or tag that ends at a segment
boundary wins, and otherwise the first segment is the ref. The new-file and upload POSTs and the archive route take the
whole tail as the ref. Raw goes through `SplitRefPath` too, so `/raw/feature/x/README.md` serves `README.md` on
`feature/x`.

A click on a name in a file, blame, commit or comparison shows where it is defined and used, and the file page has an
outline: see [code-navigation](./code-navigation.md).

Git allows `#`, `?`, `%` and `'` in refs and file names, so every link and redirect to a ref or path is built with
`internal/codeurl`: `codeurl.Path(owner, repo, kind, ref, path)` escapes each `/`-separated segment of the ref and path
with `url.PathEscape`, keeping the slashes as separators. Results, `data-path` and the `cz_tree_open` cookie keep the
decoded values; only URLs carry the escaped form. Inbound, chi routes on `r.URL.RawPath` whenever Go sets it, which
happens when the request's escaping differs from Go's (a browser leaves `'` unescaped, Go escapes it), and only then are
`{ref}` and `*` still escaped. `routeRefPath` therefore decodes the params only when `RawPath` is set; for `pct%2541`
chi already hands back `pct%41`, which a second decode would turn into `pctA`. chi isn't switched to route on the
decoded path, because `middleware/scope.go` splits the same `RawPath` so an encoded `%2F` can't shift segments between
the router and the token-target policy, and `/releases/tag/{tagName}` relies on a tag's `%2F` staying in one segment:
release links `url.PathEscape` the whole tag, and `PageReleaseDetail` decodes it the same way. The refs page's delete
buttons `url.QueryEscape` the name they send.

A tree URL whose path is a file redirects (302) to its blob URL. Tree and blob pages share the file tree sidebar
(`components.FileTreeSidebar`), built by `buildSidebarTree` from the requested ref and path. Folders the viewer opens
stay open: `static/file_tree.js` keeps them in the per-repo session cookie `cz_tree_open`, which the server reads to
render them open. A folder rendered closed loads its children once from `/fragments/{owner}/{repo}/tree/{ref}/{path}`.
The filter shows each loaded item whose name matches along with the folders above it, deriving that from the DOM without
touching `open` or the cookie. The sidebar is open on both page kinds until the viewer hides it; `cz_tree_hidden` then
keeps it hidden on both.

Pages stop at 1400px. From a 1500px window up, a button in the file's header lets the file page use the whole window.
`static/page-width.js` keeps the choice in the cookie `cz_wide`, and the server renders it as `data-wide-page` on
`<html>`, on file pages only. The header's buttons lose their names by the header's own width (`@container`), not the
window's, because Files and the outline take some of it.

---

## CodeService (`internal/service/code_service.go`)

`CodeService` has **no store dependency** — it reads git data directly from bare repos on disk via go-git. It is wired
in `services.New()` and receives `config.GitConfig` (for `ReposRoot`).

Every method that reads a code repository takes a `RefView` (`v`): what one viewer may see of it. A hidden branch, a
missing one and a hidden SHA are all `ErrRefNotFound`. See [private branches](./private-branches.md#refview).

### Key Methods

- `ResolveRef(ctx, v, ref)` → `(*object.Commit, ref, error)` — the returned ref is the branch or tag name, the full SHA,
  or HEAD's branch
- `GetTree(ctx, v, ref, path)` → `*TreeResult`
- `ListEntriesWithLastCommit(ctx, repo, ref, dir)` → `[]TreeEntryWithLastCommit` — each entry with the last commit that
  touched it; cached for 60s per repo ID, resolved commit and dir, so a new commit, or a new repo that takes a deleted
  or transferred repo's name, is always listed fresh. "Last commit" is what `git log -1 -- <path>` names, and
  `LastCommitForPath` (the blob and tree headers) agrees with it: the newest commit whose entry for the path differs
  from its parents', skipping any commit that matches a parent and following that parent alone. go-git's `PathFilter`
  log is not used, since it names the commit after a merge for paths that commit left alone. A listing resolves all its
  entries in one walk (`lastCommitsInDir`): a parent whose directory hash matches takes every pending entry without a
  tree read, and only a differing directory is compared entry by entry, so a wide directory costs one pass over the
  history, not one per untouched entry
- `GetBlob(ctx, v, ref, path)` → `*BlobResult`
- `OpenRawBlob(ctx, v, ref, path, maxBytes)` → `*RawBlob` — the file open for streaming, with `Size` and `IsBinary`;
  `ErrBlobTooLarge` past `maxBytes`. The caller closes it
- `GetBlame(ctx, v, ref, path)` → `*BlameResult`
- `GetCommits(ctx, v, ref, page, pageSize)` → `*CommitLog`
- `FilterCommits(ctx, v, ref, q, page, pageSize)` → `*FilteredCommitLog` — the commits a history query matches; see
  [Commit history](#commit-history)
- `GetCommit(ctx, v, sha)` → `*CommitDetail`
- `WriteCommitPatch(ctx, v, sha, format, w)` — the commit as a `.patch` or `.diff`; see
  [Commit patches](#commit-patches)
- `HighlightDiffs(ctx, v, files)` — fills `DiffLine.HTML` in place; see [Syntax highlighting](#syntax-highlighting)
- `ListRefs(ctx, v, defaultBranch)` → `*RefsResult` — an annotated tag's `Hash` is its tag object's
- `ListRefsPeeled(ctx, v, defaultBranch)` → `*RefsResult` — tags' `Hash` peeled to the tagged commit and `When` set
  (tagger date, else commit date), newest first, at two object reads per tag; for the refs page, which shows both and
  links a tag to its published release. Its branch delete dialog names and links the open pull requests that use the
  branch as head (`RepoService.OpenPullsByHead`): those in the repository stay open, those in other repositories close.
  One in a repository the viewer cannot read is counted, never named
- `ListBranchPage(ctx, v, defaultBranch, query, sort, page, pageSize)` → `*BranchPage` — one page of `BranchRow`s with
  each tip's last commit and its divergence from the default branch; see [Branches](#branches)
- `SplitRefPath(ctx, v, refPath)` → `(ref, path)`
- `CommitFile(ctx, v, branch, path, content, author, message)` → `(RefUpdate, error)` — Add a file's typed contents as
  one commit; `CommitFiles(ctx, v, branch, files, author, message)` → `(RefUpdate, error)` — Upload files' batch as one
  commit. Each has an `…OnNewBranch` variant; see [Editing and Deleting Files](#editing-and-deleting-files)
- `GetBranchFile(ctx, v, branch, path, maxContent)` → `*BranchFile` — the file on a branch's tip (any other ref is
  `ErrRefNotFound`) with its SHA and mode, and its content when it's text within `maxContent`
- `EditFile(ctx, v, branch, oldPath, newPath, baseSHA, content, author, message)` → `(RefUpdate, error)`;
  `DeleteFile(ctx, v, branch, path, baseSHA, author, message)` → `(remainingDir, RefUpdate, error)` — see
  [Editing and Deleting Files](#editing-and-deleting-files)
- `ContextLines(ctx, v, ref, path, blob, from, to, delta)` → `[]DiffLine` — unchanged lines a pull request's diff hides,
  highlighted and numbered on both sides, for the Files tab's expander rows; `ErrDiffStale` when the file at `ref` is no
  longer `blob`
- `DiffContent(ctx, oldPath, newPath, oldContent, newContent)` → `FileDiff` — a diff of two byte slices in the shape
  commit and pull request pages render; it reads no repository and highlights nothing
- `CreateBranch(ctx, v, name, fromRef)` → `error`
- `DeleteBranch(ctx, v, name)` → `(wasPrivate, error)`
- `CreateTag(ctx, v, name, fromRef)` → `error`
- `DeleteTag(ctx, v, name)` → `error`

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

### Result Types

- `TreeResult` — `Entries []TreeEntry` (dirs first, then files, both sorted), `Ref`, `Path`, `Breadcrumbs`
- `BlobResult` — `Lines []CodeLine`, `IsBinary bool`, `SHA`, `IsSymlink`, `IsBranch` (the ref named a branch),
  `BlameURL`, breadcrumbs
- `BlameResult` — `Lines []BlameLine` (`Author` is the email, `AuthorName` the name) with `ShowMeta bool` (true when
  commit run changes; that line also carries the commit's `Subject` and `Signature`, read once per commit), `BlobURL`,
  breadcrumbs. From `lg` the attribution column names each run's SHA, subject, author and date; between `sm` and `lg` it
  leaves the subject to the SHA's tooltip. Below `sm` the page hides the column and its legend, and opens each run with
  a full-width row naming the author, relative date, SHA and subject

The commit and blame pages show a commit's author as the account username, linked to the profile, with the address in a
tooltip. `UserService.ResolveCommitAuthors` maps addresses to usernames through the same lookup a push uses (noreply
address first, then a verified account email); an address that matches no account shows the git name, unlinked. A blob
and its blame count the same lines: the newline ending the last line doesn't start another.

- `CommitLog` — `Commits []CommitSummary`, `Ref`, `Page`, `PrevPage`, `NextPage`, `HasMore`; a `CommitSummary` carries
  its `Parents` (full hashes), and `IsMerge()` is two or more
- `FilteredCommitLog` — `CommitLog` plus `Scanned` and `Truncated`
- `CommitDetail` — full commit with `Files []FileDiff` (hunks with add/del/ctx lines), `TotalAdded`, `TotalDeleted`
- `RefsResult` — `Branches []BranchInfo` (`Name`, `Hash`, `IsDefault`), `Tags []TagInfo` (`Name`, `Hash`)

---

## Commit history

`/commits/{ref}` takes one `q` string, parsed by `internal/commitquery` (the `listquery` grammar: `key:value` tokens,
double-quoted values, the last of a repeated key wins, and a token that is no valid qualifier stays free text):

| Qualifier          | Matches                                                                                      |
| ------------------ | -------------------------------------------------------------------------------------------- |
| `author:daisy`     | a case-insensitive substring of the git author's name or email (no username mapping)         |
| `since:2026-03-01` | author date at or after the start of that UTC day                                            |
| `until:2026-03-31` | author date up to the end of that UTC day, so `since:X until:X` is the one day X             |
| `merges:only`      | commits with two or more parents; `merges:hide` drops them                                   |
| free text          | every word (or `"quoted phrase"`) appears in the whole message, any case (no regex, no SHAs) |

A `since:`/`until:` that isn't a `YYYY-MM-DD` date, a `merges:` other than `only` or `hide`, and a lone `author:` stay
free text: one more word that must appear, so `since:march lockfile` finds messages holding both. The page says so above
the chips (`Query.Invalid`). The Author, Date and Merges popovers are GET forms that send the rest of the query as `q`
plus their own fields (`author`, `since`, `until`, `merges`); `PageCommits` folds those into `q` and redirects (303) to
the canonical `?q=`, so the page works without JavaScript and every view has one address. A blank field clears its
qualifier. Days are UTC throughout the page: the filter, the day headings and the row times, which carry
`data-local-time="fixed"` so `static/local-time.js` leaves them alone.

With no `q` the page keeps `GetCommits`. With one it calls `FilterCommits`, which walks in committer-time order from the
tip like `GetCommits` and applies, per commit: `until` (skip newer), `since`, `merges`, author, then message. Paging
counts matches, and every page scans from the tip. The scan stops at the page's last match (plus one, to know there is a
next page), after `HistoryScanCap` (10,000) commits examined, or after 1.5 s, and the last two set `Truncated`: the page
then says "Searched the latest 10,000 commits" (the real count) instead of an unexplained short or empty list. `since:`
ends the walk after a run of `rangeWalkSlop` commits whose committer date is before it: a rebased run authored long ago
sits above newer work, so stopping on author dates would end too early. On a 100k-commit history the benchmark put the
capped scan at ~0.3-0.6 s and ~136 MB, the same as `GetCommits` at that depth.

A row with two or more parents shows a `Merge` badge (tooltip "Merged <short second parent>") and "merged <second
parent>" in its meta line, with or without a filter. `/commits/{ref}/{path...}` still ignores the path, filtered or not.

## Editing and Deleting Files

Writers edit, rename and delete files from the browser; each is one commit onto the branch, authored as New file's
commits are (`UserService.CommitAuthor`, so the keep-email-private setting applies).

- **Where:** the blob page shows Edit for a text file of at most 1 MiB and Delete for any file or symlink, only on a
  branch (not a tag or commit SHA), to a viewer with `CanWrite`, on a repo that isn't archived. The routes refuse the
  same cases: 404 for an unreadable repo, a ref that isn't a branch, or a path that isn't a file; 403 for a non-writer
  or an archived repo; 422 when the editor can't open the file (binary, symlink, over 1 MiB, or text a textarea would
  change: not UTF-8, or a CR outside a CRLF, per `service.IsEditableText`). Deleting a folder or submodule is 404.
- **Protected branches:** New file, edit, rename and delete are refused with 422 on a branch whose rule has
  `require_pull_request` (`BranchProtectionService.CheckWebCommit`; the edit page re-renders with the user's text kept).
  The check runs on submit, not when the page opens (the edit page also runs it to disable its direct choice). Admins
  aren't exempt; the change goes in on another branch and merges as a pull request, which the edit page's new-branch
  choice does for an edit. See [api-reference](./api-reference.md#branch-protections).
- **Push rules** ([repo-rules](./repo-rules.md)) are judged on every one of these commits, on a new branch too, and a
  refusal is a 422 with the text kept. The pages show the message pattern under the commit message. Opening the edit
  page of a protected path the viewer may not change says so and disables the commit.
- **Stale saves:** the edit page and the delete dialog carry the blob SHA they loaded. `CodeService.EditFile` and
  `DeleteFile` refuse with `ErrFileChanged` (409) unless the path on the branch still holds that blob, and otherwise
  land on the current tip, so a commit to another file doesn't block them. `gitref.Move` still turns a push mid-write
  into `ErrRefMoved` (409). Neither creates a branch, which `CommitFile` does for an empty repo.
- **Edit page** (`PageEditFile` / `SubmitEditFile`): changing the path renames the file, keeping its mode, creating
  folders and pruning the ones it empties; a target that holds anything is `ErrPathCollision` (409). An edit that
  changes neither path nor content is `ErrFileUnchanged` (422). An untouched path field is never cleaned, so a pushed
  name like `a\b.txt` isn't renamed by an edit. A refusal re-renders the page at its status with the user's path,
  content and message kept; a stale save is recovered as below. The textarea renders `"\n" + content` because the HTML
  parser drops a newline right after `<textarea>`.
- **Edit preview** (`EditPreview`): the edit page has Edit and Preview changes tabs (`role="tablist"`, arrow keys,
  Home/End). Both panes live in one form, so the textarea, path and message survive a tab switch. Preview posts the form
  with htmx to `POST /{owner}/{repo}/edit-preview/{ref}/*` on every click and swaps in `fragments.EditPreview`:
  `fragments.FileDiff` of the file on the branch against the submitted content, the same card the commit page renders
  (`service.FileDiff` in, so other pages can reuse it), whose header reads `old → new` after a rename; a rename with no
  content change shows a "Rename a → b" line instead. An identical path and content shows "No changes to commit." with
  the message the submit would give. The route has the edit page's refusals and `MaxEditFileBodyBytes`, and answers them
  as JSON `{"error"}` (a toast): 403, 404, 422 for a file the editor can't open or an invalid new path, 413 over 1 MiB.
  It commits nothing, runs no branch protection check and ignores `blob_sha`: staleness is the submit's to report. The
  diff is plain, not syntax-highlighted.
- **Edit conflict recovery** (`recoverEdit`, `internal/textmerge`): a stale save (`ErrFileChanged`, or the path gone
  from the branch) re-renders at 409 with the user's text, path and message kept, `blob_sha` moved to the current blob
  and `upstream_sha` set to the blob the user opened. When the opened and current blobs are both editable text,
  `textmerge.Merge` runs a line-based three-way merge (base = opened blob, ours = the textarea, theirs = the current
  file, all with LF breaks) and puts the result in the textarea; `fragments.FileDiff` shows opened blob → current blob
  above the form. Changes that touch or overlap and differ become `<<<<<<< your changes` / `=======` /
  `>>>>>>> <branch> (current)` blocks, as in Git, and the notice counts them. A file deleted or moved on the branch
  shows its message and the user's text with no merge and no diff; a binary, non-UTF-8, oversized or unreadable side
  skips the merge with a notice. The line-ending rule below still decides what is committed, so a merge never changes a
  file's convention. `SubmitEditFile` refuses (422, same page, `FieldError` on the contents field, focus moved there by
  `field-validation.js`) while the text holds either label line, checked before the stale check; the `=======` divider
  is not a marker, so a file that contains it commits. On that 422 the form's `upstream_sha` brings the upstream diff
  back. Resubmitting the resolved text with the new `blob_sha` commits on the current tip.
- **Commit target** (`EditFileOnNewBranch`): the commit section is a radio choice, `target=direct` (default) or
  `target=branch`, with an editable `new_branch` prefilled `<username>-patch-N` (`CodeService.FreeBranchName`, the first
  free N) and carried back as `suggested_branch`. `branch` creates the branch at the current tip of the edited branch
  and commits the edit onto it in one operation (`gitref.Move` from the zero hash, so a name taken mid-write is
  `ErrBranchExists`, 409), then runs `PushService.AfterWebCommit` on the new branch and redirects (303) to
  `/{owner}/{repo}/pulls/new?head=<new>&base=<edited branch>`; the PR is not created. The stale-save check, marker check
  and conflict flow run first for both choices, so a stale save creates no branch. A `new_branch` equal to
  `suggested_branch` that is taken gets the next free counter; any other taken name, an invalid one
  (`gitref.ValidateBranchName`) or one a `require_pull_request` rule matches is 422 with `FieldError` on the name field.
  The direct choice is disabled with the rule's message on a branch whose rule requires a pull request, and the new
  branch choice is preselected; a forged `direct` is still refused with 422 as under Protected branches. The submit
  button reads "Propose changes" for the branch choice, and the line beside it (`commitTargetNote`, on New file and
  Upload files too) says where the commit goes; the heading says only what the page is based on.
- **Add a file** (`SubmitNewFile`) commits typed contents only, with two tabs, Create new file and Preview changes, at
  full width. It offers the same choice through the shared `commitTargetFields` (`CodeService.CommitFileOnNewBranch`);
  the button reads "Propose new file". In an empty repository the choice is hidden, since there is no branch to start
  one from and the first commit creates the branch. An old `/new/{ref}#upload` link is sent on to the upload page.
- **Upload files** (`PageUpload` / `SubmitUpload`, `GET`/`POST /{owner}/{repo}/upload/{ref}[/{dir...}]`, opened from the
  Add file menu): the path field is always a destination folder (blank or `/` for the root, the `{dir}` prefilled), and
  each file lands at `<folder>/<its relative path>`, so a chosen or dropped folder keeps its layout. A file already on
  the branch is replaced; the list marks it "Replaces existing" and counts them, from `UploadCheck`
  (`POST /{owner}/{repo}/upload-check/{ref}` with `{"paths"}`, answering `{"replaced"}`), asked again when the files or
  the folder change. A failed check says so in the count line and doesn't block the commit. `static/upload-files.js`
  keeps the list (destination, size, Remove), then hands the files to the form's `file` input with one `file_path` field
  each, before the files, because a multipart file name loses its folders; the form posts natively, and without the
  script the plain `multiple` input sends bare names. The server pairs the i-th `file_path` with the i-th file and
  refuses (400) a count that differs. Limits are 25 MB a file and 100 files and 100 MB a commit (`service.MaxUpload*`);
  the client checks them first, and the server stops reading at the first one broken (413). The route is a streamed
  upload (`middleware.IsStreamedUpload`): the global form cap and the CSRF form parse skip it, CSRF reads only the token
  the layout prepends as the first part (or the header), and the route's own `MaxUploadBodyBytes` caps the body. Each
  file is spooled to a temp file, so memory holds one at a time. It is all or nothing: every path goes through
  `CleanFilePath` (`.git`, `..` and empty segments refused), duplicates and a file/folder clash in the batch are refused
  (`service.CleanUploadPaths`), as is every path that is a folder on the branch where the batch puts a file or a file
  where it puts a folder (all named, checked before any file is read), push protection scans every file and lists each
  one holding a secret, and branch protection, quota, archived and mirror checks run once, before
  `CodeService.CommitFiles` (or `CommitFilesOnNewBranch`) makes one commit. A refusal re-renders the page at its status
  with the folder, message and target kept, one alert naming the failing paths and the chosen names to pick again. Those
  fields, and the `file_path` list, come before the file input in the form's DOM (the commit card is shown after the
  files with CSS `order`), so a batch refused mid-read still carries them; without JavaScript the list names the files
  up to the refused one and adds "and any files chosen after them". The message defaults to "Add <name>" or "Add N
  files"; one file redirects to its blob, several to the folder's tree, and the new-branch choice ("Propose N files") to
  the pull request form.
- **Line endings:** a browser submits textarea line breaks as CRLF. `textareaText` turns them back into LF, or keeps
  CRLF when the original file used CRLF on every line. New file's textarea goes through it too; uploads are committed
  byte for byte. Content over 1 MiB after that is refused with 413, and `MaxEditFileBodyBytes` leaves room for CRLF
  doubling. CSRF parses a browser's form under the global cap before the route runs, so `SubmitEditFile` also refuses a
  larger `Content-Length` before reading the form.
- **Delete dialog:** posts with htmx to `DeleteFile`, which prunes the folders the deletion empties and answers
  `HX-Redirect` to the nearest folder left (or the branch's root tree). Refusals come back as JSON `{"error"}`, which
  `ConfirmDialog` shows as a toast.
- Each web commit (New file, Upload files, edit, rename, delete, the profile README editor, an applied suggestion)
  returns the `RefUpdate` it made, and its handler passes it to `PushService.AfterWebCommit`, so it runs everything a
  push does; see [git-transport](./git-transport.md#after-a-push). A refused commit runs nothing. New file, Upload files
  and edit run push protection first (`PushScanService.CheckWebContent`, the policy and text of a push): a blocking key
  is a 422 in the form's alert with the text kept, and a delete or a rename that leaves the text as it was scans
  nothing; see [git-transport](./git-transport.md). Branch rules that forbid direct commits and push rules apply;
  `block_force_push` can't trigger on a fast-forward. PR merges and wiki edits don't run them.

---

## Markdown files

A `.md` (or `.markdown`, `.mdown`, `.mkd`) blob that isn't binary or an LFS pointer opens on a rendered Preview, with a
Preview/Code switch in the file header. `?plain=1` or a line anchor (`#L12`) opens the Code view. The source is the
blob's lines, rendered with `markdown.RenderRepoFile`: a relative link or image resolves from the file's folder, a
leading `/` from the repository root, and neither climbs above the root.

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

Any other tag is dropped and its text kept, except `script`, `style`, `iframe`, `noscript`, `textarea`, `title` and the
like, which go with their content when they stand in an HTML block (inside a line of Markdown their text stays, as plain
text). `href`, `src` and every `srcset` candidate resolve as Markdown links and images do. An absolute URL must be
`http`, `https` or `mailto`; anything else is removed. The document is then parsed and written back out, so an unclosed
or stray tag can't reach the page around it. HTML nested deeper than 512 elements is all dropped.

A `<source media="(prefers-color-scheme: …)">` follows the theme picked in the app, not the system's: the layout's theme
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
- `GetIssueTemplateConfig`: `.github/ISSUE_TEMPLATE/config.yml`. `blank_issues_enabled: false` drops Blank issue from
  the chooser and sends `?blank=1` back to it, but only while templates exist, and `POST /issues/new` and the JSON API
  still take a blank issue. Each `contact_links` entry (`name`, `url`, `about`) is a card under "Other ways to get help"
  that opens in a new tab; one without a name or an `http(s)` URL is dropped. A missing, malformed or over-64 KiB file
  reads as blank issues on and no links.
- `GetPRTemplate`: `pull_request_template.md` in `.github/`, the root, `docs/`, `.gitea/` or `.forgejo/`, the first
  found.

---

## Raw Files

`RawFile` streams a file through `OpenRawBlob`. A viewer who can't read the repo gets the same 404 as for a missing
repo. An image is served with its own type, chosen by extension (`imageContentTypes`); one that isn't an `.svg` must
also be binary. Any other file is served as `text/plain; charset=utf-8`, or as `application/octet-stream` when the blob
page would call it binary (a NUL byte in the first 8000). Every raw response carries `X-Content-Type-Options: nosniff`
and `Content-Security-Policy: default-src 'none'; sandbox`, so an uploaded `.html` or `.svg` can't run script on the
forge's origin. Files over 25 MB get a 403 telling the user to clone instead, because go-git inflates a packed blob
whole before the first byte can be read.

---

## Commit page

### Commit outline

The commit page lists its changed files in `components.FileOutline`: a sticky 260 px column beside the diffs from the
`lg` breakpoint (the PR Files tab's width), and above them on narrower screens, as a `<details>` that the page renders
open and `file-outline.js` closes, so without JavaScript a phone shows it expanded. Below `lg` its summary reads "Jump
to a changed file"; with JavaScript the closed outline sticks to the top of the viewport (`data-js` on the `<nav>` gates
the sticky classes, so an open outline without the script never covers the diffs), names the current file once the
reader is in the diffs, scrolls its open list inside `60dvh`, and closes when an entry is chosen. The script sets
`scroll-padding-top` on the root below `lg` so a jump lands below the stuck outline. An entry has a status mark (`+`
added, `●` modified, `−` deleted, `→` renamed, each with a screen-reader label), the path (a rename reads `old → new`,
truncated from the left with the full path in `title`), `+n −n` or "binary", and a link to `#diff-<index>`, the id
`fragments.FileDiff` gives each card on the commit page and the PR Files tab gives each section. A mode-only change has
no flag of its own on `FileDiff` and reads as a modification with `+0 −0`. The script marks the entry of the diff
nearest the top `aria-current="location"`. Above 20 files a filter field (Alpine, hidden without JavaScript) narrows the
entries by path. An empty commit renders no outline and no column.

### File cards

Each changed file is a `fragments.CommitFileDiff`: a `<details>` whose `<summary>` is the header (caret, path, a rename
as `old → new`, `+n −n` or "binary"), so collapsing works without JavaScript. A file with more than
`view.LargeDiffLines` (400) added plus deleted lines renders collapsed, its header saying "Large diff · N lines"
(`view.CollapseByDefault`; binary and empty diffs never collapse). Its diff is still in the page, so expanding it needs
no request. `static/commit-diff.js` shows the toolbar's Collapse all / Expand all and opens a collapsed file that a
`#diff-N` link, an outline click or the page's own hash jumps to. The edit page and edit preview keep the plain
`fragments.FileDiff` card.

The toolbar's Unified | Split group (hidden below `md`) switches every file at once. Both layouts are rendered on the
server and `#diff-root[data-view]` shows one, through the Files tab's CSS, which also forces unified below 48rem. Split
rows come from `components.DiffSplitRows`, which the Files tab uses too; `components.DiffSplitTable` is the plain table,
and an added or deleted file stays one column (`components.DiffWholeTable`). The choice is kept in `localStorage` under
`cz:diff-view`, shared with the Files tab; an inline script at the top of `#diff-root` applies it before the diffs
paint. Without a stored choice this page is unified and the Files tab is split; both are unified without JavaScript.

Each file header has a Viewed checkbox, shown only with JavaScript. Ticking it collapses the file, dims its path and
outline entry, and updates the toolbar's `n / N viewed`; unticking leaves the file collapsed. Ticks live in the browser
only, under `localStorage` `cz:commit-viewed:<full sha>` (a JSON array of `components.DiffPathLabel` paths): a commit
never changes, so unlike the Files tab there is no "changed since you viewed" state to track and no server table. The
box listens for `change`, not `click`, because cancelling a click inside `<summary>` would also make the browser revert
the tick. With storage blocked the ticks work for the visit.

### Commit patches

The commit page's Download menu links `/{owner}/{repo}/commit/{sha}.patch` and `.diff`, served by `RawCommitPatch` from
`CodeService.WriteCommitPatch`. Both are the commit's first-parent diff, as the page shows it: a merge commit's against
its first parent, a root commit's against the empty tree (every file added). The diff is go-git's `object.Patch.Encode`,
with renames detected. `.patch` wraps it in the `git format-patch` mail shape (`From <sha> Mon Sep 17 00:00:00 2001`,
`From:`, `Date:`, `Subject: [PATCH] …`, the body, `---`, a diffstat, the diff, `-- `), with RFC 2047 headers and a MIME
`Content-Type` when the author or message isn't ASCII, so `git am` recreates the author, date and message. `.diff` is
the diff alone, for `git apply`. A binary file is a `Binary files a/x and b/x differ` line, not a `GIT binary patch`, so
a patch that touches one is for reading: `git apply` refuses it.

The routes need a full 40-character SHA (an abbreviated, unknown or non-commit hash is a 404, as on the commit page) and
read access (the same 404 otherwise). The response is `text/plain; charset=utf-8`, an `attachment` named
`<repo>-<short sha>.patch` (or `.diff`), with the raw files' `nosniff` and sandbox CSP, and the headers are set only
once the patch is written, so a 404 carries none of them. A download counts against the `archive` rate-limit resource
and lifts the server's read and write deadlines, as the zip does. A commit whose changed blobs add up to more than 50 MB
(both sides, read from the object headers before any diffing) is refused with a 413, since go-git holds every changed
blob in memory while it builds the patch; the patch then streams to the response rather than being buffered.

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

`CreateBranch`, `CreateTag` and `CommitFile` (when it creates a branch) refuse a name `git check-ref-format` rejects
(`..`, spaces, `~^:?*[\`, `@{`, a part starting with `.` or ending in `.lock`, a trailing `.`, and for branches a
leading `-` or `HEAD`) with `gitref.ErrInvalidName`; the create endpoints answer 422. go-git alone would store them, and
a git client could then fail to clone or fetch. Releases create their tag through `CreateTag`, so the same check backs
them.

HTMX responses swap `BranchesList` into `#branches-list` or `TagsList` into `#tags-list`, and update that tab's count
out of band.

### Branches

`CodeService.ListBranchPage` filters, sorts and pages the branches, then reads only the page's rows:

- **Query parameters**, all plain GETs: `q` (a case-insensitive substring of the name), `sort` (`name`; anything else is
  by last commit, newest first, ties by name) and `page` (20 a page; a page past the end shows the last). The default
  branch is pinned first whenever it matches.
- **A row** shows the tip commit's subject (a link to the commit), author and relative time, and its divergence from the
  default branch on the right: `3 ahead · 12 behind`, `Up to date`, `Default branch` on the default row, or
  `No shared history`.
- **Sorting by date** reads each matching branch's tip commit, cached by tip hash, so a page of 1,000 branches pays one
  object read per branch once.
- **Divergence** (`CodeService.divergence`) is one walk from both tips, as
  `git rev-list --left-right --count base...tip` counts, run only for the page's rows. It stops once either side has
  visited more than `DivergenceLimit` (2,000) commits of its own; the row then reads `2,000+` on that side and leaves
  out a side it counted nothing on, since the walk may not have reached it. History made within one second never settles
  and always ends at the cap. A capped walk can't tell "no shared history" apart, so that label appears only when both
  histories fit within the cap. Results are cached by the pair of tip hashes alone, with no repository ID and no TTL,
  because a commit hash fixes its ancestry; the cache is bounded by entry count. A worst-case page of 20 capped rows
  costs about 1.5 s cold on a 100k-commit repository.
- **Create and delete** re-render `#branches-list` for the `q`, `sort` and `page` the page sends (`hx-vals` on the New
  branch form, the query string on Delete), so cleaning up a filtered list keeps its place; deleting the last row of the
  last page shows the page before it.

### Tags

Newest first. `q` filters by a case-insensitive substring of the name and `page` works as it does for branches; creating
or deleting a tag keeps both. The tab counts are totals, so a search leaves them alone. Below `md` a row's History and
Delete sit in a "More" menu.

The repo home, tree, blob and blame pages share a branch/tag picker (`components.RefPicker`) that lists every ref from
`ListRefs`, the default branch first, and checks the one being viewed. A commit URL has no row to check, so the button
alone names it. On tree, blob and blame, each item opens the same path on that ref, so a path missing there 404s; on the
repo home, the default branch opens the home page and other refs open their tree. The commits page's ref badge links to
`/{owner}/{repo}/refs` (via `RefsURL` on `CommitsData`).

Below `lg` the repo home's sidebar follows the whole README, so a summary row above the branch row (`repoSummaryStrip`)
repeats the latest release, the top three languages and the contributor count, with jumps to their sections. Below `sm`
the commit count sits beside the branch and tag counts, which leaves the latest-commit row to the author, hash and age.

## Insights

Pulse covers one period: the last five calendar weeks in UTC, from `service.WeekWindowStart` to now. Its totals, weekly
charts and top contributors all count from that Monday, so a card's total is the sum of its chart, and each names the
dates. The Contributors page covers the whole history; its sparklines share one scale, the busiest week of any
contributor (`Sparkline`'s `peak`), so lines of equal height mean equal counts.

Pulse, Contributors and the repo home's commit count, contributors and heatmap read the default branch's Git history
(`RepoService.Contributors`, `CodeService.history`, cached per head commit), so an imported or mirrored repository shows
all of it. `Co-authored-by` trailers count as contributors. People are told apart by email address, and someone without
an account here appears by their name in Git. Line totals need a diff per commit: the page appears first and fills them
in, and leaves them out above 50,000 commits. Files over 1 MiB don't count. Stored stats serve profiles and reviewer
suggestions.

## Syntax highlighting

`internal/highlight` runs Chroma on the server and emits `<span class="hl-<token>">` with no inline colors.
`cmd/server/frontend/static/code-themes.css` holds every catalog theme, scoped by `html.dark[data-code-dark="…"]` or
`html.light[data-code-light="…"]`, then repeated under `prefers-color-scheme` for an `<html>` with neither class: the
head script sets one before paint, so only a page without JavaScript reads the system theme. The layout writes the
viewer's saved pair (Settings → Appearance, `users.code_theme_light/dark`) onto `<html>`, so the site's light/dark
toggle switches code themes with no script. Code containers carry the `hl` class for the theme's background.

Generation enforces WCAG AA: a token colour under 4.5:1 against its background, or against that background under a diff
row's add or delete tint, is moved in lightness only, keeping its hue, until it passes (`highlight.readable`). Many
catalog themes ship comments and keywords well under that (Solarized Light's keywords are 3:1). GitHub Dark, the default
dark theme, draws on the site background in place of its blue-black. `TestStylesheet_TokensMeetAAOnTheirBackground`
checks every emitted colour.

- **Where:** `GetBlob` and `GetBlame` fill `CodeLine.HTML`/`BlameLine.HTML`; the gist page and `internal/markdown`
  (fenced blocks in a known language) call `highlight.BlockWithin` against a per-page or per-document `Budget`. Diffs
  are highlighted only when a page calls `CodeService.HighlightDiffs`: `GetCommit` and `GetPullDiff` also serve
  post-receive stats and CODEOWNERS, which must not pay for it.
- **Diffs** highlight both sides' whole blobs and map lines by number, because a hunk can start inside a block comment.
  A line gets HTML only when the blob's line equals `DiffLine.Content`; anything else renders plain.
- **Caps:** sources over 512 KiB, calls over 500 ms, and diff pages past 4 MiB / 2 s render plain. Markdown highlighting
  is capped at 256 KiB / 250 ms per rendered document and, on top, 1 MiB / 1 s per HTTP request, and a gist page at 1
  MiB / 1 s; fences or files past a cap render plain. The request budget is seeded by `middleware.HighlightBudget` and
  carried on the context (`highlight.WithBudget` / `highlight.BudgetFrom`); handlers render with
  `markdown.RenderCtx(r.Context(), src)`, which charges each fence to both its document's budget (`Budget.Sub`) and the
  request's, so an issue, PR or discussion with many comments can't multiply the per-document cap. Its clock starts when
  the request does, and those pages render the top body before the comments so it is first in line. `Budget` is safe for
  concurrent use; `markdown.Render` (no context) keeps only the per-document cap. The deadline is checked between
  tokens, and a call also gives up after 1,000 empty tokens in a row (Jungle and JSONata emit them forever on input like
  `{`). Lexers are picked by filename, plus shell shebang sniffing for extensionless scripts.
- **Always plain:** Svelte, ERB, PHTML, YAML+Jinja and Go HTML Template, including as Markdown fences or other nested
  blocks. chroma's delegating lexers tokenise the whole input before returning the first token, so no deadline can stop
  them (a 256 KiB Svelte file took 4 s). At init, `highlight` replaces every delegating lexer in chroma's global
  registry with a plain stand-in, because nested lookups (`Using`, `UsingByGroup`, `lexers.Get`) resolve through that
  registry too. `TestLexers_EveryRegisteredLexerReturnsPromptly` runs every registered lexer over adversarial input;
  swap in a stand-in for any lexer it catches.
- **Themes:** the catalog is `highlight.Themes`. After changing it, run `make generate-code-themes`; a test fails while
  the committed CSS is stale. Stored IDs outside the catalog read back as the defaults (`github` / `github-dark`).
  `highlight.PlainTheme` (`plain`) is offered in both modes and has no CSS rules, so code keeps the site's own text and
  background colours. Settings → Appearance picks themes with `components.SelectMenu`, showing `highlight.Swatch`
  colours beside each name.
