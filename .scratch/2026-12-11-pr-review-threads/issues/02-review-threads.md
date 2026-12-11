# 02: Review threads: reply and resolve

Created: 2026-12-11
Category: enhancement
Status: done
Blocked by: 01

Spec: [../spec.md](../spec.md) (Review threads)

## What to build

Line comments become Review threads that can be replied to and resolved, shown as the inset card (L2 A).

- Migration: `pull_review_threads`; `pull_line_comments.thread_id`, backfilled one thread per existing
  `(pull, side, path, line)` stack with the starter (id and name) from its earliest comment; then `path`, `diff_side`
  and `line` are dropped from `pull_line_comments`. `anchor_blob` exists and stays empty until ticket 04.
- `started_by_id` and `resolved_by_id` join the account-deletion ghost reassignment list with their name columns.
- Creating a comment takes an optional `thread_id` (reply) or path/side/line (new thread), and is refused with 422
  unless the pull request is open. JSON responses carry `thread_id` and still carry `path`, `diff_side` and `line`,
  read from the thread.
- Every reader of a comment's position moves to its thread: the Files tab grouping (by thread id, replacing the
  `(side, path, line)` key), suggestion rendering, single and batch Apply suggestion.
- Deleting a comment leaves its replies; deleting a thread's last comment deletes the thread.
- Resolve and unresolve endpoints, allowed for the thread's starter, the pull request's author and writers.
- Files tab: comments grouped by thread, the card with a Reply box and a Resolve button, a resolved thread collapsed to
  one line with Show. `#thread-<id>` scrolls to, highlights and expands its thread. The existing "×" stays until
  ticket 03.
- The Reply box and "+" are offered to every signed-in reader on an open pull request.
- The file list shows each file's unresolved count; the diff summary says "N unresolved".
- Mocks: L2 and the file-list unresolved count into `pr_files.html`; L2 removed from the options page.
- `docs/pr-merge.md`: a "Review threads" section; `docs/api-reference.md`: `thread_id`, the resolve endpoints, the
  open-only rule.

## Acceptance criteria

- [x] Existing comment stacks become one thread each, with the right starter, and their JSON is unchanged apart from
      `thread_id` (migration and handler tests)
- [x] A reply joins its thread; a second comment started on the same line makes a second thread (service tests)
- [x] A comment on a closed or merged pull request gets 422 (handler test)
- [x] Starter, author and writer can resolve and unresolve; another reader gets 403 (handler tests)
- [x] Deleting the first comment keeps the replies; deleting the last removes the thread (service tests)
- [x] Deleting the account of a thread's starter or resolver succeeds and shows the ghost's name (service test)
- [x] Apply suggestion still edits the right line (existing tests pass against thread positions)
- [x] Resolved threads render collapsed with the resolver's name; Show expands them (templ test)
- [x] Unresolved counts in the file list and summary (templ test)
- [x] Mock and real Files tab checked at 1440, light and dark (also 768 and 390; real page on a throwaway server)
