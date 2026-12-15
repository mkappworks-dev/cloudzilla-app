# 08: Multi-file and folder upload in Add a file

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: 07

Spec: [../spec.md](../spec.md) (Multi-file upload). Mock: [new_file.html](../../../mockups/new_file.html) (`#upload-many`,
`#upload-error`).

## What to build

- Full width: drop `max-w-5xl` from the page wrapper in `new_file.templ`, so the Create, Preview and Upload panels all
  span the 1400px main (the editor wants the width, and the page has no metadata for a side panel). Match
  `mockups/new_file.html`.
- `new_file.templ` Upload tab: the file input gains `multiple`; a "Choose folder" button (`webkitdirectory`); a drop zone
  that walks a dropped directory (`webkitGetAsEntry`) and keeps relative paths. A list under the zone shows each file's
  destination, size and a Remove button (a real `<button>`, with the file name in its label); a count and total size; the
  hint states the limits (25 MB a file, 100 files and 100 MB in all). The commit message placeholder reads "Add N files"
  when there are several. The path field's hint explains "With several files this is the folder they go in".
- The client builds the multipart body (`FormData`): one `file` part per file and a parallel `file_path` field with its
  relative path (Go's multipart reader drops a filename's directories). The existing size pre-check script grows to the
  batch limits and counts the real body. Without JavaScript the plain multiple input still works with bare names.
- `SubmitNewFile`: one `file` part takes today's path unchanged; several call `CommitFiles` / `CommitFilesOnNewBranch`
  with `file_path` values (falling back to the filename), the path field as the destination folder, and the message
  default "Add N files". `MaxNewFileBodyBytes` becomes the batch cap (100 MB plus form overhead, check the CSRF
  form-body-limit interplay in `docs/code-browser.md` "Line endings") and the 25 MB per-file check stays. Push protection
  scans every file (`secretRefusal`; list each blocked path in the alert), and branch protection, storage, archived and
  mirror checks run once. `PushService.AfterWebCommit` runs once. Redirect: one file keeps the blob URL; several go to the
  folder's tree URL on the branch (or the pull request form for the new-branch choice).
- Refusals re-render the page at their status (400, 403, 409, 413, 422) with the message and target kept and one alert that
  names the failing paths, plus the "choose these files again" line listing the chosen names.
- Update `mockups/new_file.html`, `mockups/COVERAGE.md`; write the multi-file paragraph of `docs/code-browser.md`
  (limits, path rule, replacement, all-or-nothing) and fix the hint "One file per commit".

## Acceptance criteria

- [ ] Choosing 3 files and committing makes one commit with all 3 at `<folder>/<name>`; the redirect lands on the folder
- [ ] A dropped folder keeps its structure; `webkitRelativePath` and `file_path` agree
- [ ] Remove drops a file from the list and from the submitted body
- [ ] A single file behaves exactly as before (path, trailing `/`, redirect, message default)
- [ ] One blocked secret, one duplicate target and one over-limit file each refuse the whole batch, name the path, move no
      ref and keep the form
- [ ] The new-branch choice and a protected branch behave as for a single file; the button reads "Propose N files"
- [ ] A reader gets 403 and an archived repository 403, as today
- [ ] Real page checked at 1440 in light and dark (list, error, branch choice), with the mock beside it
