# 03: The resolve-conflicts page

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: 01, 02

Spec: [../spec.md](../spec.md) (Resolve conflicts, UI). Mock: [pr_conflicts.html](../../../mockups/pr_conflicts.html)
layout A (`#layout=files`); keep layout B only in the mock.

## What to build

- `GET /{owner}/{repo}/pulls/{n}/resolve-conflicts` (`PagePullResolveConflicts`, in `pull_resolve_page_handler.go`),
  `pages.PullResolveConflicts` and a `viewmodels_pull.go` struct. It renders from `PullConflicts` (ticket 01): the file
  list with a resolved tick or a dot per file, the selected file's editor, the sticky progress bar and Commit merge
  button, and the commit message box.
- Text files: each hunk shows the head's lines and the base's lines side by side (stacked below `md`) with Accept head,
  Accept base, Accept both and Undo; a resolved hunk collapses to its lines. "Edit the whole file" opens the merged
  text in a textarea. A `MergedAutomatically` file starts resolved and says so. Binary, mode and modify/delete files
  are a two-way choice. State lives in Alpine; the page sends final file contents to the endpoint of ticket 02.
- Commit merge stays disabled with its reason ("2 to go") until every file is resolved; a `409` shows the "moved while
  you were resolving" banner with Start again, a `422` the error beside the button. Success stashes the toast and
  reloads the pull request page (htmx-patterns).
- Access: the same viewers as the endpoint; others get the pull request page's 404 or a redirect to it with no flash.
  Not for a closed or merged pull request or a fork pull request.
- Update `mockups/pr_conflicts.html` and `mockups/COVERAGE.md` in the same commit.

## Acceptance criteria

- [ ] Resolving every file of the mock's fixture on a real pull request commits the merge and the pull request page
      shows no conflicts (integration test through the router)
- [ ] Commit merge is disabled until every file is resolved and enabled after, in a templ test and live
- [ ] A reader, a fork pull request and a closed pull request cannot open the page (handler tests)
- [ ] The stale banner shows on 409 and nothing is committed
- [ ] Keyboard: every control is reachable and named; progress is announced (`aria-live`)
- [ ] Real page and mock checked at 1440, light and dark (also 768 and 390), on a throwaway server
