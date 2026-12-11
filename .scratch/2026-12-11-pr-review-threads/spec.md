# PR review threads, pending reviews, viewed files and a blocker strip

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent

Parent: [ticket 42](../2026-11-06-uiux-desktop-9.5/issues/42-pr-review-threads.md). Design input:
[mockups/pr_review_options.html](../../mockups/pr_review_options.html). Docs to read first: [pr-merge](../../docs/pr-merge.md),
[notifications](../../docs/notifications.md), [webhooks](../../docs/webhooks.md),
[htmx-patterns](../../docs/htmx-patterns.md). Vocabulary: the "Code review" section of [GLOSSARY.md](../../GLOSSARY.md).

| Branch | Worktree | PR title |
| --- | --- | --- |
| `feat/pr-review-threads` | `.worktrees/feat+pr-review-threads` | `feat(pulls): review threads, viewed files and a blocker summary on every tab` |

One PR for every ticket below, settled with the maintainer on 2026-12-11. Each ticket is one or more commits on the
branch; tick its criteria and set `Status: done` in the commit that finishes it.

## Problem Statement

A reviewer can leave a comment on a line of a pull request's diff, and that is all. Nobody can answer it in place or
mark it done, so after two rounds of review the Files tab is a stack of comments with no way to tell which are settled.
Comments are published the moment they are written, so the author is notified piecemeal while the reviewer is still
reading, and the verdict arrives later, detached from them. Every comment carries a bare "×", which looks like "hide"
as much as "delete". A faint "+" sits on every line, unchanged ones included, so context reads as additions. On a large
pull request a reviewer has no way to record which files they have read, and a push that changes a file gives no hint
that it needs reading again. A comment is pinned to a line number, so a push that inserts lines above it leaves it
pointing at unrelated code. And only the Conversation tab says why a pull request can't merge; on Files, Commits and
Checks the conflicts and requested changes are invisible.

## Solution

Line comments become **Review threads**: each starts with a comment and collects replies, can be **Resolved** and
unresolved, and collapses to one line when resolved. A thread remembers the file content it was written against, so a
push moves it with its line, or marks it **Outdated** when the line is gone.

A reviewer can hold comments in a **Pending review**, visible only to them, and publish them all at once with their
verdict, or discard them.

Each comment's actions sit in a labelled "⋯" menu (Edit, Copy link, Delete comment…), and delete asks first. The "+"
appears only on the hovered or focused row, and works on deleted lines too.

Each file gets a **Viewed** checkbox. Ticking it collapses the file and moves a "2 / 4 viewed" count; the mark clears
itself when the file changes again, with a "Changed since you viewed" pill.

A compact blocker strip under the pull request's header, on all four tabs, lists what holds the merge back, each item
linking to where it is fixed.

The Conversation tab's review entries list the threads the review published.

## User Stories

1. As a reviewer, I want to reply to a comment on a line, so that the discussion about that line stays in one place.
2. As a pull request author, I want to answer a reviewer's line comment inline, so that I don't have to quote it in the
   conversation.
3. As a reviewer, I want to start a second, separate thread on a line that already has one, so that an unrelated
   concern isn't buried in an old discussion.
4. As a reviewer who started a thread, I want to resolve it, so that it stops asking for attention.
5. As a pull request author, I want to resolve a thread once I've addressed it, so that the reviewer sees what's left.
6. As a writer, I want to resolve any thread, so that I can tidy up a pull request I'm about to merge.
7. As anyone who can resolve a thread, I want to unresolve it, so that a wrongly closed discussion can reopen.
8. As a reader of the diff, I want a resolved thread collapsed to one line naming who resolved it, so that the diff
   stays readable.
9. As a reader of the diff, I want to expand a resolved thread, so that I can still read what was decided.
10. As a reviewer, I want to see how many unresolved threads each file has in the file list, so that I know where the
    open discussions are.
11. As a reviewer, I want the diff summary to say how many threads are unresolved, so that I know whether the review
    is finished.
12. As a pull request author, I want a thread to move with its line when I insert lines above it, so that the comment
    still points at the code it's about.
13. As a reviewer, I want a thread whose line I changed or deleted marked Outdated, so that I know the comment may no
    longer apply.
14. As a reviewer, I want to still read, reply to and resolve an Outdated thread, so that the discussion isn't lost.
15. As a reviewer, I want to hold my line comments until I'm done reading, so that the author gets one coherent review.
16. As a reviewer, I want to choose per comment between "Start a review" and "Add single comment", so that a quick
    remark doesn't have to wait.
17. As a reviewer with a pending review, I want my held comments marked "Pending", so that I can tell what others can't
    see yet.
18. As a reviewer, I want my pending review to survive closing the browser and switching devices, so that I can review
    over several sittings.
19. As a reviewer, I want the review button to read "Finish review" with a count of my pending comments, so that I
    don't forget them.
20. As a reviewer, I want to publish my pending comments with my verdict in one step, so that the author is notified
    once.
21. As a reviewer, I want to publish pending comments with a Comment verdict and no summary, so that I don't have to
    write filler.
22. As a reviewer, I want to discard my pending review, so that I can abandon a review I started by mistake.
23. As a reviewer, I want to edit and delete my pending comments before publishing, so that the review says what I
    mean.
24. As a reviewer whose pull request was merged while I was reviewing, I want to still publish my pending comments as a
    Comment, so that my work isn't lost.
25. As a pull request author, I want never to see another user's pending comments, anywhere, including the API, so that
    I only react to finished reviews.
26. As a reviewer, I want each comment's actions behind a labelled "⋯" menu, so that I can tell delete from anything
    else.
27. As a comment's author or a writer, I want deleting a comment to ask first, so that a misclick doesn't destroy a
    discussion.
28. As a reader, I want a thread to keep its replies when its first comment is deleted, so that the answers still make
    sense.
29. As a commenter, I want to edit my comment from the menu, so that I can fix a typo.
30. As anyone, I want to copy a link to a comment, so that I can point someone at it.
31. As a reviewer, I want the "+" to appear only on the line I'm pointing at or focused on, so that unchanged lines
    don't look like additions.
32. As a keyboard user, I want to reach the "+" by tabbing, so that I can comment without a mouse.
33. As a reviewer, I want to comment on a deleted line, so that I can ask why it was removed.
34. As a reviewer, I want to mark a file Viewed, so that I can track my progress through a large pull request.
35. As a reviewer, I want a viewed file to collapse, so that what's left to read stands out.
36. As a reviewer, I want a "N / M viewed" count with a progress bar, so that I know how much is left.
37. As a reviewer, I want a file I viewed to unmark itself when it changes, with a "Changed since you viewed" pill, so
    that I re-read only what changed.
38. As a reviewer, I want a file to stay viewed when a push leaves its content unchanged, so that a rebase doesn't reset
    my progress.
39. As a reviewer, I want my viewed marks on every device, so that I can continue on another machine.
40. As anyone on the Files, Commits or Checks tab, I want to see what blocks the merge, so that I don't have to switch
    to Conversation to find out.
41. As a writer, I want each blocker to link to where it's fixed, so that I can act on it in one click.
42. As a writer, I want the blocker strip and the merge box to always agree, so that I can trust either.
43. As a pull request author, I want one notification when a review is submitted, not one per comment, so that my
    inbox stays useful.
44. As a thread participant, I want to be notified of replies and single comments, so that I know when a discussion
    moves.
45. As an integrator, I want a `pull_request_review` webhook carrying the verdict and its comments, so that a bot can
    react to reviews.
46. As a reader of the Conversation tab, I want a review's entry to list the threads it published, linking to each on
    the Files tab, so that "see my comments" leads somewhere.

## Implementation Decisions

### Vocabulary and the renamed review request

- The glossary's **Review request**, **Review**, **Pending review**, **Review thread**, **Resolved**, **Outdated** and
  **Viewed** are the only names used in code, docs and the UI.
- `pull_reviews.state = 'pending'` meant "review requested". A migration renames the value to `requested` (rows and the
  check constraint from migration 121), `model.PRReviewPending` becomes `PRReviewRequested`, and every reader of the
  value follows: the review store (`ListPullIDsAwaitingReviewer`, `ListPendingReviewsForReviewer`, `RequestReview`,
  `RemovePendingReview`), the raw SQL in the pull store's review-requested filter, the "involving me" query, the
  notification store's review-requested join, the account-deletion step that drops review requests,
  `submittedReviewCount`, and the reviewer sidebar and timeline in `pull_detail.templ`. The JSON API's review `state`
  value changes from `pending` to `requested`, so `docs/api-reference.md` says so.

### Review threads

- A new `pull_review_threads` table: pull and repo, `path`, `diff_side` (`left`/`right`), `line`, `anchor_blob`
  (the blob SHA of that side's file the line numbers refer to; empty for rows the migration creates), `started_by_id`
  and `started_by_name`, `outdated_at`, `resolved_by_id`, `resolved_by_name` and `resolved_at`.
- The thread owns the position. The migration creates one thread per distinct `(pull_id, diff_side, path, line)`,
  points that stack's comments at it through a new non-null `pull_line_comments.thread_id` (cascade on thread delete),
  sets the starter from the earliest comment, then drops `path`, `diff_side` and `line` from `pull_line_comments`. The
  JSON API keeps returning those three fields on each comment, read from its thread, and adds `thread_id`. Grouping on
  the Files tab is by thread id, not by `(side, path, line)`.
- `started_by_id` and `resolved_by_id` join the account-deletion ghost reassignment list with their name columns, like
  `pull_line_comments.author_id`.
- A comment either starts a thread (path, side, line) or replies to one (`thread_id`). The existing create endpoint
  takes an optional `thread_id`; when present, path, side and line are ignored.
- Comments and replies can be created only on an open pull request; the service rejects others with 422. Archived
  repositories and pull mirrors follow the rule conversation comments already follow.
- Deleting a comment never deletes its replies. Deleting a thread's last comment deletes the thread, in the same
  transaction.
- Resolve and unresolve are their own endpoints on the thread. Allowed for the thread's starter, the pull request's
  author, and anyone with write access; anyone else gets 403. Resolution is allowed in any pull request state.
- Applying a suggestion, alone or in a batch, uses its thread's path and line. It is refused (409) when the thread is
  Outdated or its `anchor_blob` isn't the head's current blob for the path; reloading the Files tab re-anchors it.
- The Files tab groups comments by thread, not by line. Several threads on a line render in creation order. Each
  thread has an anchor (`#thread-<id>`) that the Conversation tab and Copy link use.
- Reply and the "+" are offered to every signed-in viewer who can read the repository, on open pull requests. The create
  endpoint already accepts any signed-in reader; today's UI limits the "+" to writers, so this widens who sees it.
- A thread linked as `#thread-<id>` scrolls into view, is highlighted, and expands if resolved or outdated.
- The file list shows a count of unresolved threads per file, and the diff summary says "N unresolved". Neither blocks
  merging.

### Outdated threads

- Re-anchoring is a pure function: given a thread's line, the text its `anchor_blob` holds and the file's current text,
  it returns the new line, or "outdated" when that line was changed or deleted. It maps the line through a line diff of
  the two texts. It lives in the service layer and touches no git or database.
- Right-side threads anchor on the head's blob for the path, left-side threads on the merge base's (the diff's old
  side), so a left-side thread also moves when base moves and changes the merge base.
- It runs on any load of the Files tab, by anyone, anonymous viewers included (a write on a GET, accepted): for each
  open-PR thread on a file whose current blob differs from `anchor_blob`, the service computes the new position and
  writes back `line` and `anchor_blob`, or sets `outdated_at`. The update is conditional on the `anchor_blob` it read
  (`WHERE anchor_blob = old`), so a slower load working from an older blob can't overwrite a newer result. A thread
  whose path is no longer in the diff is outdated. A merged or closed pull request is never re-anchored.
- A thread with an empty `anchor_blob` (migrated) takes the current blob on first load without moving.
- `service.FileDiff` already holds its old and new blob hashes, unexported; ticket 04 exports them.
- Outdated is sticky. Outdated threads stay readable, replyable and resolvable, and are listed collapsed above their
  file's first hunk with their last known line; threads on files no longer in the diff are listed above the first
  file.
- A thread whose line is still in the file but outside every hunk (the diff shrank) isn't outdated; it is listed with
  the outdated ones above its file's first hunk, labelled with its line, so no thread ever disappears.

### Comment actions and the gutter

- The "×" is replaced by a "⋯" button (accessible name "Comment actions") opening the existing dropdown menu: Edit
  (the comment's author only; inline form over the existing update endpoint), Copy link (everyone), and Delete
  comment… (its author or a writer), which opens a confirm dialog naming the file and line.
- The "+" is in every diff row's line-number cell, including context and deleted rows, hidden until the row is hovered
  or holds focus (`group-hover`, `group-focus-within`). A deleted row's form posts `diff_side=left` with the old line
  number: the form endpoint takes a `side` parameter and the form template stops hard-coding `right`. Split view stays
  without comment controls.

### Pending review

- A new `pull_pending_reviews` table, one row per user per pull request (`user_id` cascades on user delete).
  `pull_line_comments` gains a nullable `pending_review_id` (cascade on delete) and a nullable `review_id` set when it
  is published.
- Starting a pending review follows the Review changes button's rule: signed in, write access, open, not a draft. The
  service enforces it when a pending comment is created. Other commenters see only "Comment".
- The create endpoint takes `pending=true` to add the comment to the caller's pending review, creating it if needed;
  without it the comment is published at once. `DELETE …/pulls/{n}/reviews/pending` discards. `POST …/reviews`
  publishes the caller's pending comments with the verdict, if there are any.
- The comment form shows "Start a review" (primary) and "Add single comment"; once a pending review exists the primary
  reads "Add review comment". Replies get the same pair.
- Every read of comments and threads takes the viewer: it returns published comments plus the viewer's own pending
  ones. A thread is visible when it holds a visible comment. This covers the Files tab, the JSON list, the thread
  counts and the Conversation tab. Anonymous viewers see published comments only.
- Lookups by id take the viewer too. Another user's pending comment, and a thread holding only another user's pending
  comments, answer 404 to every endpoint (get, edit, delete, apply, reply, resolve), so neither their content nor their
  existence leaks. A writer's right to delete others' comments covers published ones only.
- Pending comments carry a "Pending" pill, can be edited and deleted by their author only, never offer Apply suggestion,
  and can't be resolved; the server refuses both.
- While a pending review exists, "Review changes" reads "Finish review" with the pending count, on Files and
  Conversation, whatever the pull request's state. This is a deliberate exception to the button's open, non-draft
  rule, so held comments are never stranded.
- The dialog's title becomes "Finish your review" and says how many pending comments it publishes. A summary is
  optional when the pending review holds at least one comment, unless the verdict is Request changes. "Discard pending
  review…" asks, then deletes the row, its comments and any thread left empty.
- Submitting is one transaction: upsert the review (unchanged semantics: a Comment never replaces a standing verdict),
  set each pending comment's `review_id`, clear `pending_review_id`, stamp `created_at` with the publish time, and
  delete the pending row.
- A Comment submitted over a standing Approve or Request changes keeps today's behaviour: the verdict row is unchanged
  and a non-empty summary is posted as a conversation comment. Its pending comments are still published and take the
  standing row's `review_id`, so they appear under that reviewer's entry on Conversation. The webhook reports the
  submitted state (`commented`), not the stored one.
- On a closed or merged pull request the dialog offers Comment only, and `SubmitReview` rejects a verdict there.
- Deleting an account deletes its pending reviews and their comments before the ghost reassignment runs, so they are
  never re-attributed to the ghost user, then deletes threads the deletion left empty. Its `pull_file_views` rows
  cascade.

### Notifications and webhook

- New behaviour: line comments notify no one today. A published single comment or reply now sends a `pr_comment`
  notification through `NotifyPRComment`, the path conversation comments use, so it reaches the pull request's
  subscribers (its author, participants and watchers; "thread" there means the pull request's subscription, not a
  Review thread) minus the actor, and it auto-subscribes the commenter. `PullLineCommentService` gains the
  thread-subscription dependency `PullReviewService` already has. Pending comments notify no one; publishing them is
  covered by the existing single `pr_review` notification.
- A new `pull_request_review` webhook event, fired on submit with action `submitted`: the review's state, body and
  author, the pull request, and the comments it published (thread id, path, side, line, body). It is off by default
  and gets its own event checkbox and `PATCH .../hooks/{id}` value.

### Conversation tab

- A review's timeline entry lists the threads holding comments with its `review_id`: path and line, the first comment's
  opening words, the reply count, a Resolved or Outdated pill, each linking to `files#thread-<id>`. Replying stays on
  Files.
- `pull_reviews` keeps one row per user, so the entry lists every thread that user has published through reviews, not
  only those of their latest submission.

### Viewed files

- A new `pull_file_views` table keyed by user, pull request and path, holding the blob SHA the user marked viewed (the
  new side's blob; the old side's for a deleted file) and when.
- The client sends the blob it rendered, so ticking a stale page never marks newer content viewed. The endpoint is a
  `PUT` to mark and a `DELETE` to unmark, HTMX and JSON, open to any signed-in user who can read the repository, in any
  pull request state and on archived repositories and mirrors (it changes nothing in the repository).
- Rows for paths that leave the diff are kept and ignored; they cascade away with the pull request or the user.
- A file is **viewed** when the stored blob equals its current blob, **changed** when it differs, and unmarked
  otherwise. Viewed files load collapsed with the checkbox ticked; changed files load expanded with the "Changed since
  you viewed" pill and the box unticked. Unticking expands the file.
- The file list shows "N / M viewed", a thin progress bar, a tick per viewed file and a dot per changed file. Only
  signed-in viewers see any of it.

### Blocker strip

- The inputs the merge box reads (draft, mergeability, standing requests for changes, approval counts, required check
  counts) are loaded by one function that both the Conversation tab and the pull request chrome call, and a second
  function turns them into the list of blockers. The merge box keeps its first-match state, which is always the
  strip's first item, so the two agree on the headline while the strip also lists the rest. Order: Draft, Conflicts,
  Changes requested (with names), Failing checks, Review required (n of m), Waiting on checks. The merge box's other
  states (Unavailable, Up to date, Ready, Waiting for a maintainer) are not blockers and show no strip.
- The strip is the compact row under the "wants to merge" line (L1 A): an uppercase "Blocked" label, then one link per
  blocker. Conflicts, requested changes and failing checks are destructive-coloured; approvals and pending checks are
  warning-coloured. Requested changes and approvals link to the Conversation tab's merge box, checks link to the Checks
  tab, conflicts link to the merge box's command list.
- A draft shows only "Draft". Nothing renders when the pull request is ready, merged or closed, or when mergeability
  couldn't be computed and nothing else blocks. Every viewer who can read the pull request sees the same strip,
  anonymous ones included, as they see the merge box.
- Commits, Checks and Files now compute mergeability, which they didn't before. The cost is accepted.

### Mocks and docs

- Each ticket moves its section of `mockups/pr_review_options.html` into the standing mocks it affects (`pr_files.html`,
  `pr.html`, `pr_commits.html`, `pr_checks.html`), updates `mockups/COVERAGE.md`, and deletes that section. The last
  ticket deletes the file.
- `docs/pr-merge.md` gains a "Review threads" section (threads, resolution rights, outdated, pending review, viewed).
  `docs/notifications.md`, `docs/webhooks.md` and `docs/api-reference.md` change with the tickets that touch them.

## Testing Decisions

- Tests exercise behaviour through the highest seam that sees it, never private helpers. Three seams, all existing:
  1. **Service tests against `cloudzilla_test`**: threads and replies, resolve permissions, delete keeping replies,
     pending review create, submit, discard and visibility to others, account deletion with every new user reference,
     Viewed state after a blob change, the renamed `requested` state, the out-of-order re-anchor write, the blocker
     function. Prior art: `pull_review_dismiss_test.go`, `pull_review_request_test.go`.
  2. **The re-anchoring function**, table-driven over pairs of texts: insert above, delete above, edit the line, delete
     the line, file emptied, identical text.
  3. **Handler and templ tests** for what reaches the browser: the JSON list and the Files page leave out another
     user's pending comments, and every by-id endpoint answers 404 for one; the overflow menu shows only the actions the viewer may take; the strip renders the same
     blockers on all four tabs; the webhook payload shape. Prior art: `pull_review_htmx_test.go`,
     `pull_line_comment_handler_test.go`, `line_comments_test.go`, `review_dialog_test.go`.
- The migrations are tested on a database holding comment stacks, to prove the backfill.
- No browser end-to-end test. Each ticket checks its mocks and the real page at 1440 in light and dark.

## Out of Scope

- A branch protection setting that makes unresolved threads block merging.
- Multi-line comments and comment ranges.
- Commenting in split view.
- Full threads with code context on the Conversation tab.
- Reviews by readers (write access stays required to submit a review).
- A per-submission review history: `pull_reviews` keeps one row per user.
- Notifications or webhooks for resolving a thread or marking a file viewed.
- The account data export: it keeps exporting the user's own line comments as today, pending ones included, without
  threads, resolution or viewed marks.

## Further Notes

- The branch was stacked on `fix/uiux-polish-wave-3`, which merged as #353; it is restacked onto `main` before the
  first commit.
- Migrations take the next sequential numbers in ticket order.
- The comment-form and "+" audience widens from writers to every signed-in reader (see Review threads). That matches
  the API today, but it is a visible change to who can comment from the Files tab.
- The create endpoint starts rejecting comments on closed and merged pull requests, which it accepts today.
- Ticket 09 lands last and deletes `mockups/pr_review_options.html`. When every ticket is done, ticket 42 is set to
  `done`.

## Tickets

| #   | Ticket                                                            | Blocked by |
| --- | ----------------------------------------------------------------- | ---------- |
| 01  | [Rename the review request state](./issues/01-rename-review-request-state.md) | —          |
| 02  | [Review threads: reply and resolve](./issues/02-review-threads.md)  | 01         |
| 03  | [Comment actions and the gutter "+"](./issues/03-comment-actions-and-gutter.md) | 02 |
| 04  | [Outdated threads](./issues/04-outdated-threads.md)                 | 02         |
| 05  | [Pending review](./issues/05-pending-review.md)                     | 01, 02     |
| 06  | [Review notifications and webhook](./issues/06-review-notifications-webhook.md) | 05 |
| 07  | [Reviews on the Conversation tab](./issues/07-reviews-on-conversation.md) | 05   |
| 08  | [Viewed files](./issues/08-viewed-files.md)                         | —          |
| 09  | [Blocker strip on every tab](./issues/09-blocker-strip.md)          | —          |

08 and 09 have no blockers but land in this order after 07, so migrations number in sequence and 09 can close the
options mock.

## Comments

2026-12-11 (maintainer, grilling session): decisions Q1–Q22 settled; one PR for all tickets.
