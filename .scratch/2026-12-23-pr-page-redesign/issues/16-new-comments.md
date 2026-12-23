# Remember which comments you have read

Created: 2026-12-23
Category: enhancement
Status: ready-for-agent
Blocked by: 11, 13

Spec: [../spec.md](../spec.md).

## What to build

Comments by others since you last looked are marked new. The Conversation tab says “4 new”, the sidebar leads to them,
and opening a conversation clears it.

## Scope

- Migration: a row per user and conversation holding when it was last seen, and a row per user and pull request
  holding when they first opened it. Both cascade with the user and the pull request.
- New means published by someone else after the viewer last saw that conversation, or after their first visit if they
  never opened it. The author's first visit is the pull request's creation. The first visit after the upgrade
  therefore marks nothing as new.
- A review's comments use their publish time, which `PullReviewStore.Submit` already sets.
- A row with new comments gets an “N new” tag, shows the newest comment's words and sorts to the top of Unresolved.
  Opening it clears the tag without moving the row; the new comments inside stay marked until they have been on screen
  for three seconds. “Show new” opens only those rows.
- Seeing the conversation on Files changed counts as opening it.
- Marking as seen is a POST from the browser, never a side effect of a GET. Without JavaScript nothing is marked.
- Your own comments are never new. A signed-out viewer has no marks.

## Acceptance criteria

- [ ] The count is the same on all five tabs and drops as conversations are opened
- [ ] The count is one query per page
- [ ] An edit doesn't make a comment new again; a reply on a resolved conversation does count
- [ ] Another person's pending comments never count
- [ ] The data export includes the new tables or the docs say why not
