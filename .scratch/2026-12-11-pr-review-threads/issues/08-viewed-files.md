# 08: Viewed files

Created: 2026-12-11
Category: enhancement
Status: done
Blocked by: —

Spec: [../spec.md](../spec.md) (Viewed files)

## What to build

- Migration: `pull_file_views` keyed by user, pull request and path, with the viewed blob SHA and time; cascades on
  user and pull request delete. Rows for paths that leave the diff are kept and ignored.
- `PUT` and `DELETE` endpoints taking the path and the blob the page rendered (HTMX and JSON), open to any signed-in
  reader of the repository in any pull request state, archived repositories and mirrors included.
- Export `service.FileDiff`'s existing blob hashes (shared with ticket 04; whichever lands first does it).
- Files tab, signed-in viewers only: a "Viewed" checkbox at the right of each file header; viewed files load collapsed;
  changed files load expanded with "Changed since you viewed"; unticking expands. The file list shows "N / M viewed", a
  progress bar, a tick per viewed file and a dot per changed file (L5).
- Mocks: L5 into `pr_files.html`; section removed from the options page.
- `docs/pr-merge.md` and `docs/api-reference.md`.

## Acceptance criteria

- [x] Marking stores the sent blob; a later blob makes the file changed; the same blob after a rebase keeps it viewed
      (service test)
- [x] A deleted file is keyed by its old blob (service test)
- [x] Ticking from a stale page never marks the newer content viewed (service test)
- [x] Anonymous viewers see no checkbox or count, and the endpoint answers them 401 (templ and handler tests)
- [x] Deleting the account removes its marks (service test)
- [x] Mock and real Files tab checked at 1440, light and dark (also 768 and 390; real page on a throwaway server)
