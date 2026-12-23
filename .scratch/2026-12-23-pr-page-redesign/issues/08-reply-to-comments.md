# Reply to a pull request comment

Created: 2026-12-23
Category: enhancement
Status: ready-for-agent

Spec: [../spec.md](../spec.md).

## What to build

Every general comment on a pull request has a Reply bar, and its replies sit under it. You can quote, edit your own,
copy a link and delete.

## Scope

- `comments` gains `parent_id` and `deleted_at`. Earlier migrations' tests re-run every later file, so the migration
  must be safe to run twice.
- Replies are one level deep: a reply to a reply joins the same conversation. A reply sends the notifications, mail,
  webhook, mentions and activity event a new comment does.
- Deleting a comment that has replies clears its body and sets `deleted_at`, leaving “This comment was deleted.” above
  them. Deleting the only one removes the row, and the dialog says so. Who may delete does not change.
- Reply, Quote reply and Edit open the full Markdown box. Comments on code get the same “⋯” menu.
- Every reader of `comments` skips deleted rows: list counts and `sort:comments`, the Conversation count,
  participants, export, the comments API.
- It shows on the present Conversation page until ticket 11.

## Acceptance criteria

- [ ] Issue comments behave as before
- [ ] Tests cover a reply to a reply, delete with and without replies, a closed pull request, a private repository and
      a reply to a comment on another pull request (`404`)
- [ ] The migration is tested when run twice
- [ ] `docs/pr-merge.md` and `docs/api-reference.md` describe the fields
