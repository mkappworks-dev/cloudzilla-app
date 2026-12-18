# Code history and branches

Created: 2026-12-15
Category: enhancement
Status: done

Parent: "Feature gaps" 5 (branch and history context) and 7 (multi-file upload) in the wave 10 re-score of
[the UI/UX audit](../2026-11-06-uiux-desktop-9.5/audit.md). Docs to read first: [code-browser](../../docs/code-browser.md),
[git-transport](../../docs/git-transport.md) ("After a push", web commits), [secret-scanning](../../docs/secret-scanning.md)
(push protection), [htmx-patterns](../../docs/htmx-patterns.md). Vocabulary: [GLOSSARY.md](../../GLOSSARY.md). Benchmark
precedent: [ticket 117](../2026-11-06-uiux-desktop-9.5/issues/117-last-commit-benchmark.md).

Design: layouts are mocked in `mockups/` ([refs.html](../../mockups/refs.html), [commits.html](../../mockups/commits.html),
[commit.html](../../mockups/commit.html), [new_file.html](../../mockups/new_file.html),
[upload_file.html](../../mockups/upload_file.html)), checked at 1440 in light and
dark. Every ticket kept its mock and the page in step; the mocks now match the shipped pages.

| Branch                           | Worktree                                      | PR title                                                                              |
| -------------------------------- | --------------------------------------------- | ------------------------------------------------------------------------------------- |
| `feat/code-history-and-branches` | `.worktrees/feat+code-history-and-branches`   | `feat(code): branch context, history filters, commit outline and patch, multi-file upload` |

One PR for every ticket below. Each ticket is one or more commits on the branch; tick its criteria and set
`Status: done` in the commit that finishes it.

## Problem Statement

The code pages answer "what is in this repository" and not "what is going on in it":

- **Branches.** The refs page lists a branch as a name and a seven-character hash. To learn whether `feat/x` is live, a
  maintainer opens each one: who touched it last, when, and how far it is from `main`. With 80 branches there is also no
  way to find one but the browser's find, and the list never pages.
- **History.** Commit history is a flat, newest-first list with no way to ask "what did Daisy change in March" or "which
  commit mentioned the lockfile". It is also ordered by committer time across every merged-in branch, so a merge's
  second-parent commits are interleaved with `main`'s own, and nothing marks which row is the merge.
- **A commit.** The page is a stat line and then every file's diff in one scroll. A 40-file commit has no table of
  contents, and nobody can take the change away as a patch to apply elsewhere.
- **Adding files.** Add a file commits one file. Seeding a repository with a project's files, or adding six images to
  `docs/`, is six commits and six round trips.

## Solution

**Branches get context.** Each row shows the branch's last commit (subject, author, relative time) and how far it is
from the default branch ("3 ahead, 12 behind"). The list pages (20 a page), sorts by most recent commit with the default
branch pinned first, and has a name search. Counts are exact up to a cap and read "1,000+" beyond it.

**History gets filters and merge markers.** The commit history takes `author:`, `since:`, `until:`, `merges:only|hide`
and free text that matches the commit message, in one `q` string in the URL, with a search field, Author, Date and Merges
menus, chips and a result count. A merge commit carries a **Merge** badge naming its second parent.

**A commit gets an outline and a patch.** A sticky outline lists the changed files with their status and `+/−` counts,
each a link to that file's diff. A Download menu offers `.patch` (a `git am`-able mail) and `.diff` (a plain unified
diff).

**Add files adds several at once.** Uploading moves off Add a file onto its own Upload files page, which takes many
files, or a folder, and commits them together as one commit on the branch or on a new branch.

## Decisions

These were taken while writing the spec, from the code and the audit; none has been through a grilling session with the
maintainer yet, so each is open to a veto before its ticket starts.

- **Ahead/behind is against the default branch, and only for the rows on the page.** One baseline reads at a glance; a
  per-branch "compare to" would need a picker per row. The counts for a page of 20 are computed, never for all 1,000
  branches. A tag row has no counts.
- **Counts are capped, not skipped.** A walk visits at most 2,000 commits per branch; past that the row shows `2,000+`.
  `commitRange` can't stop among commits written in one second, so a scripted 100k-commit history would otherwise read to
  the root per row (the case ticket 117 measured). Ticket 01's benchmark kept 2,000 (`DivergenceLimit`).
- **The pair of tips is the cache key.** A commit hash fixes its ancestry, so "how far apart are tip A and tip B" never
  changes. The cache is keyed by the two hashes alone (no repo ID, no TTL), bounded by entry count. This differs from
  `ListEntriesWithLastCommit`'s 60 s cache, which is keyed by repo because it lists a directory that a delete and
  re-create can change.
- **Branches sort by last commit time, newest first, default pinned.** It puts live work on top, which is what the audit
  asked for. Name order is the `sort=name` alternative. Sorting needs each branch's tip commit, one object read per
  branch, cached by tip hash.
- **No stale or active tabs, and no per-row compare link.** The compare page is
  [pull-request-review-workflow](../2026-12-15-pull-request-review-workflow/spec.md)'s, now on main; a row doesn't link
  to it. Creating and deleting a branch keep today's behaviour.
- **The history filters are a scan, and the scan is bounded.** A filtered request examines at most 10,000 commits or
  1.5 s, whichever comes first, and says so when it stops ("Searched the latest 10,000 commits"). `since:` stops after a
  run of commits older than the date, as git's own `--since` walk does (the `rangeWalkSlop` idea in `commit_range.go`), so a
  recent window is cheap. Ticket 03's benchmark kept 10,000 commits and 1.5 s.
- **Date means author date, in UTC days,** matching the day headings on the page. `since:2026-03-01` is the start of that
  day and `until:2026-03-31` is the end of that day, so a one-day range is `since:2026-03-05 until:2026-03-05`.
- **`author:` is a case-insensitive substring of the git author's name or email.** The commit page resolves addresses to
  usernames, but going from a username to every address a person ever committed with needs an index this spec doesn't
  build. `author:@me` is out of scope for the same reason.
- **Free text matches the whole commit message,** subject and body, case-insensitively. There is no regex and no SHA
  search (the ref picker and URLs cover a SHA).
- **A new package, `internal/commitquery`, parses the history `q`.** It follows the grammar of `internal/listquery` (key:value
  tokens, quoted values, unknown keys stay text, canonical `String()`, `Without`) but does not edit it, because
  [list-filtering-and-triage](../2026-12-15-list-filtering-and-triage/spec.md) is changing `listquery` and
  `components/list_filter.templ` on its own branch. The page's controls are a new `components.HistoryFilterBar` that reuses
  the `ListFilterChip` and `ListFilterData` shapes read-only. Both branches are now on main; the two parsers stay
  separate (Out of Scope).
- **The patch is the first parent's diff.** For a merge commit, as on the commit page, and for a root commit against the
  empty tree. A binary file is the line `Binary files a/x and b/x differ`, as go-git writes it; such a patch is for reading,
  not `git apply`. `.patch` is the `git format-patch` mail shape with `From:`, `Date:` and `Subject: [PATCH]`; `.diff` is
  the same diff without the mail headers.
- **Patch downloads count against the `archive` rate-limit resource** (100 an hour, as the zip does), since a huge commit's
  patch is the same kind of cost.
- **The outline lists every changed file** with no cap of its own, and gains a filter field above 20 files. It is the
  commit page's own table of contents: the page already renders every file.
- **Upload is its own page, not a tab.** `GET`/`POST /{owner}/{repo}/upload/{ref}[/{dir...}]`, opened from the Add file
  menu's "Upload files" item (today `/new/{ref}#upload`). Add a file keeps two tabs, Create new file and Preview changes,
  and both pages are full width (no `max-w-5xl`). Preview only ever covered typed contents, so a tab beside it that it
  never previewed was confusing; GitHub splits the two the same way. An old `/new/{ref}#upload` link lands on the upload
  page.
- **Multi-file upload commits to the same branch as one commit,** with one commit message and one target choice
  (`direct` or a new branch). Limits: 25 MB a file (unchanged), 100 files and 100 MB a request. Peak
  memory is one file, not the sum.
- **The upload page's path is always a folder** (blank for the repository root, trailing `/` optional), and each file,
  one or many, lands at `<folder>/<its relative path>` under its own name. A dropped or chosen folder keeps its structure.
  Renaming an upload is a later edit; the typed path that names a file stays on Add a file.
- **A file already on the branch is replaced,** as a single upload does today, and the commit page shows it as a
  modification. The upload list can't know the branch's current files without a lookup per row, so it doesn't warn: an
  accepted cost, listed under Out of Scope.
- **All or nothing.** One bad path, a path that is a file in one place and a folder in another, two files for one path, or
  one blocked secret refuses the whole batch with the offending paths named, and no commit is made.
- **Folder drops need JavaScript;** the plain `<input multiple>` works without it but sends bare file names.

## User Stories

1. As a maintainer, I want each branch row to show its last commit, so that I can tell live work from abandoned work.
2. As a maintainer, I want to see how many commits a branch is ahead of and behind the default branch, so that I know
   what merging or rebasing it involves.
3. As a maintainer, I want a count that stops at a stated cap, so that a huge history never makes the page hang.
4. As a user, I want to search branches by name, so that I can find one among many.
5. As a user, I want the list in pages, newest activity first, with the default branch always on top.
6. As a writer, I want creating and deleting a branch to keep my search and page, so that cleaning up many branches
   doesn't reset the list after each delete.
7. As a user, I want to filter history to one author, so that I can see what a person changed.
8. As a user, I want to filter history to a date range, so that I can see what changed in a window.
9. As a user, I want to search commit messages, so that I can find the commit that mentioned a change.
10. As a user, I want to hide merge commits, or see only them, so that history reads as the work or as the integration.
11. As a user, I want a Merge badge on a merge commit that names its second parent, so that I can tell which row joined a
    branch.
12. As a user, I want every filter in the URL, so that I can share a filtered history and use back and forward.
13. As a user, I want a stated reason when a search stopped early, so that an empty result isn't mistaken for "no such
    commit".
14. As a reader of a commit, I want an outline of the changed files with their status and line counts, so that I can jump
    to the file I care about.
15. As a reader, I want a status for each file in the outline (added, modified, deleted, renamed), so that I can see the
    shape of the change before reading it.
16. As a user, I want to download a commit as a patch, so that I can apply it to another clone with `git am`.
17. As a user, I want to download a plain diff, so that I can read or review it in another tool.
18. As a writer, I want to select several files at once, or drop a folder, so that I can add them in one step.
19. As a writer, I want one commit for all of them, with one message, so that history says what I did once.
20. As a writer, I want to see the list of chosen files, remove one, and see each file's destination, so that I can fix a
    mistake before committing.
21. As a writer, I want a refused batch to name the paths that failed and keep my message and branch choice, so that I can
    retry without redoing the form.
22. As a writer, I want the same protections as a single upload (branch protection, quota, push protection, archived and
    mirror refusals, the new-branch choice), so that the batch is not a way around them.

## Implementation Decisions

### Branches

- **Service.** `CodeService.ListBranchPage(ctx, owner, repoName, defaultBranch, query, sort, page, pageSize)` returns
  `[]BranchRow` (`Name`, `Hash`, `IsDefault`, last commit `Subject`, `AuthorName`, `AuthorEmail`, `When`, and
  `Ahead`/`Behind` with a `Capped` flag), a total, and `HasMore`. It filters names (case-insensitive substring), sorts,
  slices the page, and only then reads divergence for the page's rows. `ListRefs` and `ListRefsPeeled` stay for the
  ref picker, the New branch dialog and everything else that wants names; `BranchInfo` is not widened.
- **Divergence.** `CodeService.Divergence(ctx, repo, baseTip, tip, cap)` returns `(ahead, behind int, capped bool)` and
  is the only place that caches. It reuses the `commitRange` and `findMergeBase` machinery with a visit limit; a
  `commitRange` call stays exact for every other caller. `ForkDivergence` and `APICompare` are not changed.
- **Handler and page.** `PageRefs` reads `q`, `sort` (`updated` or `name`) and `page` from the query string; every control
  is a plain GET. `fragments.BranchesList` renders a `BranchRow` list, a search field, a result count when filtered and a
  pager (`components.Pager`). Create and delete (`/api/repos/{o}/{r}/branches`) re-render the list with the `q`, `sort`
  and `page` the page sent as `hx-vals`; a delete that empties the current page falls back to the previous one.
- **Row.** `name` (link to the tree), default badge, then a line: subject (link to the commit), author, relative time,
  and on the right `3 ahead · 12 behind` (the default row says "Default branch"; equal says "Up to date"). The row's
  actions are unchanged. Tags are untouched.

### History

- **Parser.** `internal/commitquery.Parse(raw) Query` with `Text`, `Author`, `Since`, `Until` (`time.Time`, UTC),
  `Merges` (`""`, `only`, `hide`). A malformed date (`since:march`) stays free text and is reported in the bar's notice,
  like `listquery`'s unknown values. `String()` writes the canonical form; `Without(key)` drives the chips.
- **Service.** `CodeService.FilterCommits(ctx, owner, repoName, ref, q commitquery.Query, page, pageSize)` returns the
  `CommitLog` shape plus `Scanned int`, `Truncated bool` (the scan cap or budget ended it). It walks in committer-time
  order like `GetCommits`, and applies the filters per commit: `since` after a slop run of commits older than it,
  `until` by skipping newer ones, `merges` on `len(ParentHashes) > 1`, then author, then message. An unfiltered request
  still takes `GetCommits`. Offset paging is kept (`?page=`), and a page past the budget reports `Truncated` instead of
  scanning further.
- **Merge markers.** `CommitSummary` gains `Parents []string` (full hashes). A row with two or more parents shows a
  `Merge` badge with a tooltip "Merged <short second parent>", and a "Merge" mark in the meta line. They show with and
  without a filter, and the PR commits list reuses nothing (it has its own rows).
- **Page.** `HistoryFilterBar`: a search field (free text and qualifiers), an Author popover (a text input), a Date
  popover (two `<input type="date">` fields), a Merges menu (All commits, Hide merges, Only merges), chips, and
  "N commits" with Clear filters. Each popover is a GET form, so the page works without JavaScript. An empty result
  says "No commits match these filters." with Clear filters. A truncated result says how many commits were searched. The
  ref badge and Browse code keep their place.
- **Out of the filters' reach.** `PageCommits` ignores the `{path...}` in `/commits/{ref}/{path...}` today: a file's
  history shows the whole ref's. Filters apply to the ref, as the unfiltered page does; the path bug is its own ticket.

### Commit page

- **Outline.** A `FileOutline` component beside the diffs: on 1440 a sticky left column (the file tree sidebar's width), on
  narrow screens a collapsed `<details>` above the diffs. Each entry: a status mark (added, modified, deleted, renamed),
  the path (a rename reads `old → new`), `+n −n`, and a link to `#diff-<n>`. `fragments.FileDiff` gains the matching
  anchor id. A filter field appears above 20 files, narrowing by path in the browser.
- **Patch.** `GET /{owner}/{repo}/commit/{sha}.patch` and `.diff`, `RawCommitPatch` in the same handler file as
  `DownloadArchive`. `CodeService.WriteCommitPatch(ctx, owner, repoName, sha, format, w)` streams from go-git's
  `object.Patch.Encode`. Readable by anyone who can read the repository (the same 404 as the commit page), served as
  `text/plain; charset=utf-8` with `Content-Disposition: attachment; filename="<repo>-<short sha>.patch"`, `nosniff` and
  `default-src 'none'; sandbox` like raw files. A full SHA only: an abbreviated one is a 404, as on the commit page. A
  Download menu in the commit header lists the two links.

### Multi-file upload

- **Service.** `CodeService.CommitFiles(owner, repoName, branch string, files []UploadedFile, author, message)` and
  `CommitFilesOnNewBranch(…)`, where `UploadedFile` is a path and an `io.Reader` opened by the caller. It cleans every path
  (`CleanFilePath`), refuses duplicates and file/folder collisions before writing anything, writes each blob as it reads
  it (so memory holds one file), builds one tree with `insertEntry`, and makes one commit through `commitOnto` (or
  `commitNewBranch`). `CommitFile` stays as it is for typed contents.
- **Page.** A new `upload_file.templ` page (mock `mockups/upload_file.html`): breadcrumb and title "Upload files", an
  "Upload to folder" field, the drop zone and file list, then the commit card. The submit button stays disabled until a
  file is chosen and reads "Commit N files" / "Propose N files". `new_file.templ` loses its Upload tab, its `file` input
  and the `UploadName` note; its Alpine `x-data` sends a `#upload` hash to the upload page.
- **Form.** The upload input takes `multiple`, and a "Choose folder" button (`webkitdirectory`) and a drop zone that
  walks a dropped directory. The client builds the multipart body itself: one `file` part per file plus a `file_path` field
  carrying its relative path (Go drops directories from a multipart filename). A list under the zone shows each file's
  destination and size with a Remove button; the commit message placeholder reads "Add N files". The size check
  (today `newfile-form`'s submit script, moved to the upload form) grows to the 100 MB and 100-file limits. Without JavaScript the plain input still
  works, one name per file.
- **Handler.** `PageUpload` and `SubmitUpload` in `repo_files_page_handler.go` / `repo_files_handler.go`. `SubmitUpload`
  reads one or many `file` parts and always goes through `CommitFiles`; `SubmitNewFile` keeps typed contents only, and
  the upload tests in `repo_files_handler_test.go` move to `SubmitUpload`. A new `MaxUploadBodyBytes` is the batch cap
  (100 MB plus form overhead), applied on the upload route; the router-wide `MaxFormBodySize(MaxNewFileBodyBytes)` must
  not cut the upload body short. The 25 MB per-file check stays. Push protection scans every file and a refusal lists each blocked path; branch protection, storage quota, mirror and archived
  checks run once. `PushService.AfterWebCommit` runs once with the one `RefUpdate`.
- **Refusal copy.** One alert names the failing paths ("2 files weren't added: `a/b` is a folder on this branch, `c.txt` is
  listed twice") with the form kept, as the single-file alert does. The already-chosen files are re-listed as "choose
  again", since a browser can't restore a file input (the existing `UploadName` note, generalised).

### Docs and vocabulary

`docs/code-browser.md` gets the branch rows and divergence, the history query, the outline and patch routes, and multi-file
upload, each written by the ticket that builds it; `docs/api-reference.md` gets the two patch routes' note if they are
reachable by a token (they are session-only today, like the archive route); `GLOSSARY.md` gains **Divergence** (how many
commits a branch is ahead of and behind another) and **Merge commit** if it isn't already defined, under "Repositories".

## Testing Decisions

- `Divergence` and `FilterCommits` are tested on go-git repositories the way `code_service_walk_test.go` and
  `merge_base_test.go` are: a branch ahead, behind and diverged, a merge, a criss-cross, a cap exactly hit and
  exceeded, a same-second history (the case `commitRange` can't stop in), and the cache returning the same result for the
  same pair on two repositories with the same commits.
- `commitquery` is a table test beside `listquery_test.go`: round-trips, a quoted value, a bad date staying text, a
  repeated key, canonical order.
- **Large repositories.** Tickets 01 and 03 each ship a before/after benchmark on the 100k-commit fast-import repository
  (see the large-repo harness note in the ticket 117 comments), run once, with the numbers in the ticket's comments: the
  branches page with 200 branches, and a filtered history for a rare author and for a one-month window. The acceptance
  criterion is a request that stays under 2 s with the cap applied, not a regression threshold.
- Handler tests follow the existing patterns (`code_browser_test.go`, `pull_merge_box_actions_test.go`): status codes,
  that a private repository answers 404 to every new route, an unreadable repository's patch is a 404, HTMX create/delete
  keep `q` and `page`.
- Upload: a multipart test with many `file` and `file_path` parts for the commit's tree and a single `RefUpdate`; each
  refusal moves no ref; a blocked secret in one file stops all; the single-file form still works byte for byte.
- Visual checks of every new or changed page at 1440 in light and dark on a throwaway server, with the mock beside it,
  and with and without JavaScript for the filter and upload forms.

## Out of Scope

- Per-row Compare links and any comparison page (the review-workflow spec's), stale/active branch tabs, a branch rename
  and a "last pushed by" distinct from the last commit's author.
- `author:@me`, mapping usernames to every committing address, regex or SHA search, a `path:` qualifier, and saved
  searches (the URL is the saved search).
- Making the file-scoped history (`/commits/{ref}/{path...}`) honour its path, and the history JSON API gaining
  `author`/`since`/`until` parameters. Both are worth their own tickets.
- A graph view of history, first-parent-only history, and keyset (`after=`) paging.
- Binary patches that `git apply` accepts (`GIT binary patch` blocks), patches for a range or a pull request, and patch
  downloads in the JSON API.
- An upload warning that names the files it will replace, uploads to a protected branch other than through the existing
  new-branch choice, a JSON API for multi-file commits, and resumable or chunked uploads.
- Moving the filter bars of the two features onto one component (`HistoryFilterBar` and `ListFilterBar`), or folding
  `commitquery` into `listquery`.

## Comments

**Claude, 2026-12-18.** All nine tickets are done. What shipped differs from the text above in these ways (each
ticket's Comments has the detail):

- **Final caps.** Divergence stops at 2,000 commits a side (`DivergenceLimit`; a worst-case page of 20 capped rows is
  ~1.5 s cold on 100k commits). A filtered history scan stops at 10,000 commits (`HistoryScanCap`) or 1.5 s (worst
  request ~0.6 s, ~136 MB). A capped branch row leaves out a side it counted nothing on (`2,000+ behind`), and "No
  shared history" shows only when both histories fit within the cap.
- **`since:`** matches on the author date, as decided, but ends the walk on a run of committer dates older than it, so a
  rebased run authored long ago doesn't end the search early (ticket 03).
- **Patch downloads** are refused with 413 when the commit's changed blobs (both sides, sized from the object headers)
  add up to more than 50 MB, since go-git holds them all in memory; the patch then streams to the response. No token
  scope admits the patch routes (nor the archive): a PAT or OAuth-app token gets 403 `insufficient_scope`, and
  `docs/api-reference.md` says so.
- **Upload limits.** 25 MB a file, 100 files and 100 MB a commit (`service.MaxUpload*`), enforced by the client, by
  `SubmitUpload` while it reads, and again in `CommitFiles`. The route is a streamed upload: the global form cap and the
  CSRF form parse skip it, CSRF reads only the leading `csrf_token` part (at most 16 KB before authentication), and
  `MaxUploadBodyBytes` (100 MB + 1 MB) caps the body. Each file spools to a temp file, so memory holds one at a time.
- **Upload is its own Upload files page** (`/{owner}/{repo}/upload/{ref}[/{dir}]`), and Add a file keeps only Create
  new file and Preview changes, both full width. The form posts natively rather than building the body with `fetch`:
  `static/upload-files.js` puts the kept files into the `file` input with a `file_path` field before each.
- **New tag** moved from the inline form at the bottom of the Tags card to a dialog opened from the Tags header, like
  New branch; a refused name in either dialog shows inside it rather than as a toast (ticket 02).
- **Tablet and mobile.** Below `md` a branch row stacks its name and last commit over the counts and actions, a commit
  history row moves its CI, Merge, signature and SHA cluster under the subject, and the history search takes its own
  line on phones; tag rows stack below `sm`. The commit outline collapses into a `<details>` below `lg`.
- Docs: `GLOSSARY.md` gained **Divergence** and **Merge commit**, and **Qualifier** covers the history search;
  `docs/list-pattern.md` links the history bar as a second filter-bar implementation.

**Claude, 2026-12-18.** History free text matches word by word, not as one phrase: every whitespace-separated word must
appear in the message (case-insensitive, any order), and a double-quoted value stays one phrase. "lockfile fix" then
finds "fix: bump Lockfile deps", which a phrase match missed. An invalid qualifier such as `since:march` is one more
word in that set, so the notice "searched as text" stays true. `git log --all-match --grep` per word is the model.
