# 05: Pending review

Created: 2026-12-11
Category: enhancement
Status: done
Blocked by: 01, 02

Spec: [../spec.md](../spec.md) (Pending review)

## What to build

A reviewer holds comments and publishes them with the verdict (L6 A).

- Migration: `pull_pending_reviews` (one per user per pull request, `user_id` cascading); `pull_line_comments`
  `pending_review_id` and `review_id`.
- API: the create endpoint's `pending=true` adds to the caller's pending review, creating it; the service enforces
  the review rule (signed in, write access, open, not draft). `DELETE …/pulls/{n}/reviews/pending` discards.
  `POST …/reviews` publishes the pending comments with the verdict.
- Comment and reply forms: "Start a review" / "Add review comment" plus "Add single comment" for viewers who may
  review; others see "Comment".
- Every comment and thread read takes the viewer and returns published comments plus the viewer's own pending ones:
  Files tab, JSON list, unresolved counts, Conversation counts. By-id lookups take the viewer too, and another user's
  pending comment, or a thread holding only such comments, is 404 to get, edit, delete, apply, reply and resolve.
- Pending comments: "Pending" pill, editable and deletable by their author only, no Apply suggestion, no Resolve,
  enforced on the server.
- "Review changes" → "Finish review" with the count while a pending review exists, on Files and Conversation, in any
  state.
- Dialog: "Finish your review", the pending count, summary optional with at least one pending comment unless Request
  changes, "Discard pending review…" with confirmation.
- Submit in one transaction: upsert the review, set `review_id`, clear `pending_review_id`, stamp `created_at`, delete
  the pending row. A Comment over a standing verdict keeps today's behaviour, and its comments take the standing row's
  `review_id`. Discard deletes the row, its comments and threads left empty.
- Closed or merged pull request: Comment only, and `SubmitReview` rejects a verdict.
- Account deletion deletes the user's pending reviews and their comments before the ghost reassignment, then threads
  left empty.
- Mocks: L6 into `pr_files.html` and `pr.html`; section removed from the options page.
- `docs/pr-merge.md` (pending review), `docs/api-reference.md` (`pending`, the discard route, `POST /reviews`
  publishing).

## Acceptance criteria

- [x] Another user, an anonymous viewer and the JSON list never see a pending comment (service and handler tests)
- [x] Another user, a writer included, gets 404 for get, edit, delete, apply, reply and resolve on a pending comment or
      its thread (handler tests)
- [x] A reader without write access can't create a pending comment (handler test)
- [x] Submit publishes every pending comment with the review; a second submit starts clean (service test)
- [x] A Comment submitted over a standing Approve publishes the pending comments and leaves the Approve standing
      (service test)
- [x] Comment with no summary succeeds when pending comments exist; Request changes without one fails (service test)
- [x] Discard removes the comments and empty threads, leaving threads with published comments (service test)
- [x] A merged pull request accepts Comment and rejects Approve (service test)
- [x] Deleting the account removes its pending review and its comments; none end up owned by the ghost (service test)
- [x] Mock and real Files and Conversation tabs checked at 1440, light and dark (also 768 and 390; real page on a throwaway server)
