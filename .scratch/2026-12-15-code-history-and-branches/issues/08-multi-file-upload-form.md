# 08: Upload files page with multi-file and folder upload

Created: 2026-12-15
Category: enhancement
Status: done
Blocked by: 07

Spec: [../spec.md](../spec.md) (Multi-file upload). Mocks: [upload_file.html](../../../mockups/upload_file.html)
(`#many`, `#one`, `#error`) and [new_file.html](../../../mockups/new_file.html) (Upload tab gone, full width).

## What to build

- **Upload is its own page.** `GET /{owner}/{repo}/upload/{ref}` and `/upload/{ref}/*` (`PageUpload`, in
  `repo_files_page_handler.go`) and the matching `POST` (`SubmitUpload`, in `repo_files_handler.go`), with the same auth,
  read-only (mirror, archived) and writer checks as `/new`. The `*` is the starting folder, pre-filled in the field. A new
  `upload_file.templ` page: breadcrumb and title "Upload files", "Committing to <ref>", an "Upload to folder" field
  (optional, blank for the root), the drop zone and file list, then the commit card (message, direct or new branch).
- **Add a file loses its Upload tab.** `new_file.templ` keeps Create new file and Preview changes; drop the Upload tab,
  the `file` input and the `UploadName` note, and send a `#upload` hash to the upload page (old bookmarks). Drop
  `max-w-5xl` from the wrapper on both pages so every panel spans the 1400px main.
- **Menu.** `repo_toolbar.templ`'s "Upload files" item (shared by the repo home and tree pages) links to the upload page
  for the same ref and folder instead of `/new/{ref}/{dir}#upload`. Real code touching upload today, all of which this
  ticket updates: `repo_toolbar.templ`, `new_file.templ`, `repo_files_handler.go` (`SubmitNewFile`'s `file` part),
  `viewmodels_repo.go` (`NewFileData.UploadName`), `router.go` and their tests. Mocks already updated: `new_file.html`,
  `upload_file.html`, the Add file menus in `repo.html` and `tree.html`, `index.html`, `COVERAGE.md`.
- **Form.** The file input takes `multiple`; a "Choose folder" button (`webkitdirectory`); a drop zone that walks a
  dropped directory (`webkitGetAsEntry`) and keeps relative paths. A list shows each file's destination
  (`<folder>/<relative path>`), size and a Remove button (a real `<button>` with the file name in its label), plus a count,
  total size and Remove all. The hint states the limits (25 MB a file, 100 files and 100 MB in all) and that files
  already on the branch are replaced. The submit button is disabled until a file is chosen and reads "Commit N files" /
  "Propose N files"; the message placeholder reads "Add <name>" for one file and "Add N files" for several.
- **Body.** The client builds the multipart body (`FormData`): one `file` part per file and a parallel `file_path`
  field with its relative path (Go's multipart reader drops a filename's directories). The size pre-check moves from
  `newfile-form` to the upload form and counts the real body against the batch limits. Without JavaScript the plain
  multiple input still works with bare names.
- **`SubmitUpload`** always calls `CommitFiles` / `CommitFilesOnNewBranch`: the path field is the destination folder,
  each file lands at `<folder>/<file_path or filename>`, and the message defaults to "Add <name>" or "Add N files". A new
  `MaxUploadBodyBytes` (100 MB plus form overhead) is the route's cap; check that the router-wide
  `MaxFormBodySize(MaxNewFileBodyBytes)` and the CSRF form-body limit (`docs/code-browser.md` "Line endings") don't cut
  it short. The 25 MB per-file check stays. Push protection scans every file (`secretRefusal`; list each blocked path),
  and branch protection, storage, archived and mirror checks run once. `PushService.AfterWebCommit` runs once. Redirect:
  one file to its blob URL, several to the folder's tree URL on the branch, or the pull request form for the new-branch
  choice.
- **`SubmitNewFile`** keeps typed contents only. Move the upload cases of `repo_files_handler_test.go`
  (`CommitsAnUploadAtTheCap`, `UploadKeepsItsOwnName`, the oversized-form case) to `SubmitUpload`, adjusted to the
  folder rule, and drop the `file` part handling from `SubmitNewFile`.
- Refusals re-render the upload page at their status (400, 403, 409, 413, 422) with the folder, message and target kept,
  one alert naming the failing paths, and the "choose these files again" line listing the chosen names.
- Keep `mockups/upload_file.html`, `mockups/new_file.html` and `mockups/COVERAGE.md` in step with the shipped pages;
  write the upload paragraph of `docs/code-browser.md` (page and route, limits, folder rule, replacement,
  all-or-nothing) and fix the hint "One file per commit".

## Acceptance criteria

- [x] "Upload files" in the Add file menu opens `/upload/{ref}/{dir}` with the folder pre-filled; `/new/{ref}#upload`
      lands there too
- [x] No `#upload` link or `UploadName` is left in `internal/` (grep)
- [x] Add a file shows only Create new file and Preview changes, full width, and commits typed contents as before
- [x] Choosing 3 files and committing makes one commit with all 3 at `<folder>/<name>`; the redirect lands on the folder
- [x] One file lands at `<folder>/<name>` and redirects to its blob
- [x] A dropped or chosen folder keeps its structure; `webkitRelativePath` and `file_path` agree
- [x] Remove drops a file from the list and from the submitted body
- [x] One blocked secret, one duplicate target and one over-limit file each refuse the whole batch, name the path, move no
      ref and keep the form
- [x] The new-branch choice and a protected branch behave as on Add a file; the button reads "Propose N files"
- [x] A reader gets 403 and an archived or mirror repository 403, as on `/new`
- [x] Both real pages checked at 1440, 820 and 390 in light and dark, with no horizontal overflow (upload list, error, branch choice; Add a file tabs), with the
      mocks beside them

## Comments

**Claude, 2026-12-16.** Done, with these choices and deviations:

- **The form posts natively, not by `fetch`.** `static/upload-files.js` keeps the list, and on submit puts the files into
  the form's `file` input (`DataTransfer`) with one hidden `file_path` each, placed before the files, then lets the
  browser submit. Redirects and the server's refusal page then work as on any form, and the no-script path is the same
  form with bare names. The real body is measured against `MaxUploadBodyBytes` before sending, and the client also
  refuses a duplicate destination, a file over 25 MB, over 100 files or over 100 MB.
- **CSRF and the caps.** `/{owner}/{repo}/upload/...` is a streamed upload (`middleware.IsStreamedUpload`), so neither
  the global `MaxFormBodySize(MaxNewFileBodyBytes)` nor CSRF's form parse touches it; the route's own
  `MaxBodySize(MaxUploadBodyBytes)` (100 MB + 1 MB) caps it. Because the layout injects `csrf_token` as the form's first
  child, CSRF reads only that first part (at most 16 KB before authentication) and puts the bytes back in front of the
  body. Tests: a 50 MB browser-session upload commits, a 105 MB one is refused at 413 having read no more than the cap,
  and a token missing, misplaced, wrong or past the peek is a 403 before 16 KB are read.
- **Streaming.** `SubmitUpload` reads the multipart body part by part and spools each file to a temp dir (removed after
  the request), stopping at the first file over 25 MB, the 101st file or the byte past 100 MB. Push protection reads
  one spooled file at a time; `CommitFiles` opens them in turn. Fields are capped at 64 KB and 116 in all.
- **Pairing.** The i-th `file_path` goes with the i-th file; any `file_path` count other than the file count is a 400.
  Each relative path and the folder go through `CleanFilePath` (the folder's own problem is named once), then
  `service.CleanUploadPaths` (exported from ticket 07, with `FilePathReason`) catches duplicates and file/folder pairs
  before the secret scan, so no alert is recorded for a batch refused on its paths.
- **Upload page GET** uses `editableRepo`, so an archived or mirror repository answers 403 on the page as well as the
  POST (`/new` only refuses those on POST).
- **The `#upload` grep.** Add a file sends an old `#upload` hash on with `location.hash.slice(1) === 'upload'`, so the
  grep for `#upload` in `internal/` outside tests comes back empty; the toolbar links straight to `/upload/{ref}/{dir}`.
- **Secrets.** One key in two files is one alert (an alert is per secret), so both rows link to the same alert.
- **Visual check.** Throwaway server on a seeded scratch DB, with `mockups/upload_file.html` (`#many`, `#one`,
  `#error`) and `new_file.html` beside it, at 1440, 820 and 390 in light and dark: upload page empty, several files,
  one file, branch choice, refused batch (a secret), Add a file and its Preview tab, and the Add file menu. No
  horizontal overflow, no page errors. Through the browser: 4 files chosen, one removed, committed as one commit of 3
  under `uploads/`; a chosen folder committed as one commit keeping `site/img/icons/...`; one file redirected to its
  blob; the branch choice read "Propose 2 files" and landed on the pull request form; `/new/main/docs#upload` landed on
  `/upload/main/docs`. The mock's refusal copy now matches the page (with the alert link) and its label reads "Upload
  files" as the page does.

