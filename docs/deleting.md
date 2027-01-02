# Deleting issues, pull requests and discussions

Closing keeps an item readable. Deleting removes it for good, for personal data, a secret or spam. Why it is final:
[ADR 0022](./adr/0022-deleting-a-conversation-is-final-and-leaves-its-number.md).

## Who can

Someone who can manage the repository, in a browser session, after
[confirming who they are](./access-control.md#confirming-sensitive-actions) and typing the item's number. No token can
delete or ask for it, there is no API route, and `cz` has no command. It works in an archived repository too.

**Delete** is in the sidebar of the item. In the selection bar of the issue and pull request lists it takes up to 100
items and asks for their count. They go one by one, so a failure leaves the others deleted, and the answer names those
that are still there.

## What goes

- The text, comments, reviews, drafts of reviews, reactions, labels and project cards.
- Feed entries, notifications, subscriptions, saved threads and stored webhook deliveries.
- Images that nothing else in the instance shows.
- For a pull request, its Runs with logs, artifacts and caches, and `refs/pull/<n>/head`. An unfinished Run stops.

`DeletionStore.Purge` does this in one transaction, and leaves a row in `deleted_conversations`: kind, number, who,
when, and whether the item was hidden. Files and Git refs are listed in its `cleanup` column, removed right after, and
tried again every hour until that works.

What foreign keys don't reach is named in `Purge` one by one. `deletion_purge_test.go` fails for a column that could
name an item and that it doesn't know, so a new table has to be added there. Whatever writes about an item after its
request has answered (feed, notifications, webhooks) checks for the row in the same statement (`notDeleted`). Both lock
the repository before the item, as deleting a repository does.

Below the item no lock order holds, because cascades take rows in an order that Postgres chooses. So Postgres can end a
transaction for a deadlock. These run theirs again (`retryDeadlock`), at most three times in all: deleting an account, a
repository or a conversation, submitting a review and transferring a repository. They do nothing outside the database
before that, except a transfer: once its directories have moved, it isn't repeated.

Webhooks get [`deleted`](./webhooks.md#deleted-issues-and-pull-requests) with the number of the issue or pull request,
unless it was private.

## What stays

- **The number.** The next item never gets it.
- **Branches**, and commits on a branch or a tag.
- **The audit log**: `issue.delete`, `pull.delete` or `discussion.delete`, with the number and the author. A merged pull
  request adds its merge commit and who approved it. The entry for a hidden item has neither number nor author.
- **Secret alerts.** A location in a commit that only the pull request held loses its file, line and commit.
- `#42` in other text, without a link.

## What it can't reach

- Emails and webhook messages already sent, and pages open in somebody's browser.
- Forks and clones.
- The message of a squash or merge commit, which may hold the title.
- An account export made before, which expires within 7 days.
- Backups. Restoring one from before the deletion brings the item back.

## The old address

| Viewer                    | The item was visible to readers         | It was a private issue, or a pull request on a private branch |
| ------------------------- | --------------------------------------- | ------------------------------------------------------------- |
| Can manage the repository | `410`, with the date and who deleted it | The same, and that it was private                             |
| Can read it               | `410`, with the date                    | `404`, the same as a number never used                        |
| Can't read it             | The missing repository's page           | The missing repository's page                                 |

The item's routes under `/api/v1` answer `410` with `{"error":"issue was deleted"}`, or the same `404`.

## Pull requests

- **Merge queue.** Its entry leaves the [queue](./merge-queue.md) first. While the entry is merging, the answer is
  `409`.
- **Stacks.** A member leaves [as when it is closed](./stacked-prs.md#closing): the one above moves to its base and is
  restacked. In a read-only repository it is marked Needs restack instead. Several members go from the top down, so a
  whole Stack goes without a branch being rewritten.
- **Commits.** From the first deleted pull request on, a commit that no branch, tag or pull request holds is not found
  for anyone who doesn't manage the repository (`repositories.strict_commits_since`,
  [strict commits](./private-branches.md#strict-commits)).
- **On disk** those commits stay until [`cz-admin gc`](./configuration.md#cz-admin-gc) removes the loose ones, once they
  are 14 days old. Commits that came packed, with an import for example, are never removed.

To remove a commit from a branch, rewrite the branch and push it. Revoke a leaked secret all the same.

## Requests

**Settings → Contributions → Delete what they opened** says whether authors can ask for their own items to be deleted.
They can by default; the other choice is administrators only.

- An author has **Request deletion** in the sidebar, with an optional reason. Somebody who can manage deletes directly,
  and a [banned](./contributions.md) account can't ask. An account that claimed an imported item is its author.
- **The item stays visible while it waits.** Only its author and administrators see the request. The dialog tells the
  author to edit out what is private.
- An administrator deletes the item, which approves the request, or declines, with an optional answer.
- There is one request for each item. A declined one is final; after a withdrawn one the author can ask again.
- Turning the setting off stops new requests. Waiting ones can still be decided.
- Administrators are notified of a request, and the author of the decision, but not of who made it
  ([notifications](./notifications.md)). The audit log has `deletion.request`, `deletion.withdraw` and
  `deletion.decline`.

## Not supported

- Restoring a deleted item
- Deleting through the API or `cz`
- Deleting several discussions at once, or everything one person wrote
- Hiding an item while its request waits
- Removing commits from a branch
