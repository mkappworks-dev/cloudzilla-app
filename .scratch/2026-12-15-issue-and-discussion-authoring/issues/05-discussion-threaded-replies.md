# Threaded discussion replies

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent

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
- Standing mock: `discussion_detail.html`, `COVERAGE.md`. Docs: `docs/notifications.md` notes that a parent reply's
  author is already a subscriber, so no new recipient rule; `docs/api-reference.md` notes the re-parenting.

## Acceptance criteria

- [ ] A reply to a reply nests under the root; a reply to a nested reply lands under the same root with "replied to";
      a `parent_id` from another discussion is rejected; tests in `internal/service` and `internal/handler`
- [ ] Mark as answer appears on top-level replies only; marking and unmarking still update the banner
- [ ] The posted reply appears in its thread without a reload, counts update, and the form closes; works with the
      no-JavaScript form post (redirect to the anchor)
- [ ] A reply notifies the parent author through the existing subscriber path, and not a muted one; test
- [ ] Hide/Show and the inline form are keyboard operable; a deep link to a collapsed reply opens it
- [ ] Standing mock updated; verified at 1440 in light and dark
- [ ] `npm run fmt:check` passes
