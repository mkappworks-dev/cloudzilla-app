# Threaded discussion replies

Created: 2026-12-15
Category: enhancement
Status: done

Spec: [../spec.md](../spec.md).

## Scope

- `DiscussionService.CreateReply`: a `parentID` must name a reply of the same discussion (else a validation error the
  handler maps to 400); a parent that itself has a parent is replaced by that parent's id, so depth never exceeds one.
- `DiscussionService.SetAnswer` refuses a reply that has a parent (top-level only); the page hides Mark as answer on
  nested replies.
- View model: `view.DiscussionThread{Root RenderedDiscussionReply, Replies []RenderedDiscussionReply}` built in the
  handler from the flat list (order: roots by time, children by time). A nested reply carries `ReplyToName`, the author
  of the reply it was written to, shown as "replied to <name>" linking to that reply's anchor.
- `discussion_detail.templ`: each thread is the root card plus an indented list with a left rule and a Hide/Show toggle
  (`<details open>`, "Hide 3 replies"); every card has a Reply button that opens one inline form at the foot of its
  thread, prefilled with `@name `, posting `parent_id`. The form is an HTMX fragment: the response swaps the new card
  into its thread and refreshes both reply counts (reuse `discussionReplyCount`). The bottom composer still posts a new
  top-level reply. Locked discussions and signed-out viewers get no Reply buttons.
- Anchors: `#reply-<id>` for a nested reply opens its thread if collapsed. The answer banner keeps linking to the answer.
- The reply count counts every reply, nested or not.
- Added after review: `discussion_replies.reply_to_id` (migration 168) keeps the reply actually answered while
  `parent_id` stays the root; the inline form posts `reply_to`, and "replied to" names that reply's author and links to
  it, falling back to the root. The migration lifts pre-existing depth-2 rows under their root. `CreateReply` and
  `SetAnswer` answer 400 only for the service's validation errors and 500 otherwise. Reply is a link to
  `?reply_to=<id>#reply-box-<root>` that server-renders the thread's form open, so it works without Alpine.
- Standing mock: `discussion_detail.html`, `COVERAGE.md`. Docs: `docs/notifications.md` notes that a parent reply's
  author is already a subscriber, so no new recipient rule; `docs/api-reference.md` notes the re-parenting.

## Acceptance criteria

- [x] A reply to a reply nests under the root; a reply to a nested reply lands under the same root with "replied to";
      a `parent_id` from another discussion is rejected; tests in `internal/service` and `internal/handler`
- [x] Mark as answer appears on top-level replies only; marking and unmarking still update the banner
- [x] The posted reply appears in its thread without a reload, counts update, and the form closes; works with the
      no-JavaScript form post (redirect to the anchor)
- [x] A reply notifies the parent author through the existing subscriber path, and not a muted one; test
- [x] Hide/Show and the inline form are keyboard operable; a deep link to a collapsed reply opens it
- [x] Standing mock updated; verified at 1440 in light and dark
- [x] "replied to" names the reply answered (Alice/Carol/Bob), falls back to the root when `reply_to_id` is NULL or
      gone; depth-2 rows are flattened by migration 168; service, view and handler tests
- [x] Only validation errors are 400; other failures are logged and answered 500; test
- [x] With Alpine off, Reply opens the thread's form via `?reply_to=` and the plain post answers 303 to `#reply-<id>`;
      handler test; checked at 1440, 768 and 390 in light and dark
- [x] `npm run fmt:check` passes

## Comments

**Claude, 2026-12-15:** Review follow-ups: "replied to" named the thread root for a reply to a nested reply, because
re-parenting dropped the target; `reply_to_id` now keeps it. Errors other than validation were answered 400; they are
500 now. The inline form needed Alpine to open; Reply is now a link that renders it open server-side. A form id added
for that link made htmx settle the swapped thread with the old form's attributes and left the form open, so the link
targets the textarea instead. Posting with JavaScript fully off still fails the CSRF check, as every form in the app
does: the token is added by the layout script.
