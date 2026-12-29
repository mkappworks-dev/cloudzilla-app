# Delete issues, pull requests and discussions

Created: 2026-12-28
Category: enhancement
Status: ready-for-agent

Roadmap stream [39](../../docs/roadmap/streams/39-delete-conversations.md). Written against `11063959`. Docs to read
first: [access-control](../../docs/access-control.md), [private-branches](../../docs/private-branches.md),
[contributions](../../docs/contributions.md), [stacked-prs](../../docs/stacked-prs.md),
[storage](../../docs/storage.md), [webhooks](../../docs/webhooks.md). ADR:
[0022](../../docs/adr/0022-deleting-a-conversation-is-final-and-leaves-its-number.md).

| Branch                      | Worktree                               | PR title                                                               |
| --------------------------- | -------------------------------------- | ---------------------------------------------------------------------- |
| `feat/delete-conversations` | `.worktrees/feat+delete-conversations` | `feat(access): delete issues, pull requests and discussions for good` |

**(Q1)** to **(Q16)** refer to the decisions at the end. An "item" is an issue, a pull request or a discussion.

## Problem Statement

An item can be closed, never removed. Someone who pastes a customer list into an issue, or a spammer who opens forty,
leaves text that everybody who can read the repository keeps finding: on its page, in search, in the feed and in
notifications. Only deleting the whole repository removes it.

Issue, pull request and discussion numbers each come from the highest one in their table. Removing the newest row alone
would hand its number to the next item, and old links would lead to the wrong thing.

## Solution

1. Administrators delete an item for good, from its page or several from a list.
2. Authors can ask for their own to be deleted, where the repository allows it, and an administrator decides.
3. A small record without any text stays, so that the number is never used again and the old address can say what
   happened.

## User Stories

1. As an administrator, I want to delete an issue that holds personal data, so that no one can read it here again.
2. As an administrator, I want to delete the forty issues a spammer opened in one step.
3. As an administrator, I want to see what a deletion can't reach before I confirm it.
4. As an author, I want to ask for my issue to be deleted without drawing attention to it in public.
5. As an administrator, I want to decide whether authors may ask.
6. As a colleague with an old link, I want to read that the issue was deleted, not wonder whether I lost access.
7. As somebody who couldn't see a private issue, I must not learn from its deletion that it existed.
8. As the operator of a connected tool, I want to be told, so that it can drop its copy.

## Implementation Decisions

### Who (Q1, Q9, Q13)

- `CanManage` on the repository: the owner, organization owners and the `admin` role. A superadmin needs admin mode.
- Every deletion and every approval takes `ReauthService.Confirm`. The permission check comes first, then the typed
  number, then the confirmation, so a typo spends no attempt.
- Browser sessions only. There is no JSON route for deleting, asking or deciding, no token scope admits the page routes,
  and the Workflow token is refused.
- Archived repositories and mirrors too: `CheckContentWritable` isn't asked, because it protects Git content. In an
  archived repository a Stack member above is marked Needs restack, since its branch may not be rewritten.

### The dialog

- One item: its title, what goes, what can't be reached, and a field for its number. `422` in the dialog's error slot
  when it doesn't match.
- A pull request adds: its branch stays, named; the member above that will be restacked; for a merged one, that its
  commits stay while reviews and approvals are lost (Q3).
- What can't be reached: emails and webhook messages already sent, backups, forks and clones, and the title of a squash
  commit.
- Afterwards the browser goes to the list with the toast "Issue #42 deleted".

### Gone at once (Q2)

One transaction writes the record, removes the rows and queues what lies outside the database. Nothing is kept for a
restore.

| Table or copy                                                                                                              | What happens                                                                              |
| -------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------- |
| `issues`, `pull_requests`, `discussions` (search vectors included)                                                         | Row deleted                                                                               |
| `comments`, `mentions`, `reactions`, `discussion_replies`, `discussion_labels`, `issue_labels`, `pull_labels`, assignees     | Cascade                                                                                   |
| `pull_reviews`, `pull_pending_reviews`, `pull_review_threads`, `pull_line_comments`, `pull_review_requested_teams`          | Cascade, unsubmitted drafts of others included                                            |
| `pull_events`, `issue_events`, `pull_file_views`, `pull_visits`, `pull_conversation_reads`, `pull_earlier_heads`            | Cascade                                                                                   |
| `pull_issue_links`                                                                                                         | Cascade. An issue the pull request closed stays closed                                    |
| `issue_events.pull_id` on other issues                                                                                     | Set null: "closed", without a link                                                        |
| `pull_events.detail` on other pull requests of a Stack                                                                     | Holds only the number and branch names; stays                                             |
| `project_cards`                                                                                                            | Cascade: the card goes                                                                    |
| `events` (the feed) | Cascade. `fix/activity-feed-leaks` adds `issue_id` and `comment_id`; this adds `pull_id`, filled in for stored rows, for pull requests opened, merged and closed and comments on them. A refused insert means the item is gone, and is not logged as a warning |
| `notifications`                                                                                                            | Deleted, except the answer to a request                                                   |
| `thread_subscriptions`, `saved_threads`                                                                                    | Deleted; they have no foreign key to the item                                             |
| `webhook_deliveries`                                                                                                       | Deleted, those waiting for a retry included; what is queued in memory is dropped          |
| `workflow_runs` of a pull request, with jobs, steps, logs, artifacts, reviews and sources                                  | Deleted (Q6); deliveries of the `workflow_run` event about them too                       |
| `ci_caches` with the scope `refs/pull/<n>/head`                                                                            | Deleted                                                                                   |
| `commit_statuses`                                                                                                          | Stay without a link; a pending one becomes "Cancelled"                                          |
| `secret_scan_locations`, `secret_scan_events`                                                                              | Those of commits that nothing else holds lose the file, line, ref and commit. The alert stays, and holds a hash and a hint |
| `symbol_files`                                                                                                             | Rows of files that only the blocked commits hold go; they contain names from the code. So do the rows of any table stream 41 (symbol search) adds, by whichever of the two merges second |
| `attachments` and their objects                                                                                            | Deleted at once, unless other text in the instance names the token                        |
| `import_items`                                                                                                             | Stay, so that a retry doesn't bring the item back; no text in them                        |
| `audit_log`                                                                                                                | Stays, and never held a title or text                                                     |
| `account_exports`                                                                                                          | Finished ones expire within 7 days (Q15); new ones don't contain the item                 |
| `refs/pull/<n>/head`                                                                                                       | Deleted                                                                                   |
| Text elsewhere that names `#42`                                                                                            | Stays, as plain text without a link                                                       |

- **Work outside the database** (objects, the ref) is queued in the record's `cleanup` column in the same transaction,
  done right after it, and repeated by an hourly sweep until it succeeds. The item is unreachable from the commit on:
  attachment, artifact and log rows are gone, and a pull request ref without a pull request resolves to nothing.
- **Late writers.** Feed entries, notifications and webhook messages are written after a request has answered. Each of
  them checks, in the statement that writes, that the item has no record.
- **A new table or copy** that names an item must be added to the purge. A test lists every foreign key to the three
  tables and every column named like one, and fails for one it doesn't know.

### Pull requests (Q3, Q5, Q7)

- Any state. Deleting takes the merge lock of the repository, so that it can't interleave with a merge.
- A Stack member leaves as when it is closed (`StackService.leave`), before the row goes.
- Unfinished Runs are deleted like the others. A runner that works on one is told to stop at its next heartbeat, and
  whatever else it reports gets the answer for a Job it doesn't hold.
- No branch is deleted. Commits on a branch or a tag stay readable.
- **Blocked commits.** `repositories.strict_commits_since` is set by the first pull request deleted, and
  `InviteListStore.Strict` answers true for it as for `private_refs_since`: for everyone who doesn't manage the
  repository, a commit that no branch, tag or pull request holds is not found. It is a column of its own because
  `private_refs_since` also decides what the audit log masks.
- `cz-admin gc` removes loose objects once they are 14 days old. Commits that came packed with an import stay on disk.
  The docs say both.

### The record and the old address (Q4)

- `deleted_conversations`: `repo_id`, `kind`, `number`, `was_hidden`, `deleted_by` (set null), `deleted_at`, `cleanup`.
  No title, author or text.
- The next number is one more than the highest of the table, `number_floor` and the records of that kind.
- `was_hidden` is set for a private issue and for a pull request with a private head or base.

| Viewer                                     | Item was visible to readers                       | Item was hidden                               |
| ------------------------------------------ | ------------------------------------------------- | --------------------------------------------- |
| Can manage                                 | "This issue was deleted", date, and by whom       | The same, and that it was private             |
| Can read the repository                    | "This issue was deleted", with the date           | Not found, byte for byte a number never used  |
| Can't read the repository                  | The missing repository's page                     | The missing repository's page                 |

- The status is `410`. The item's JSON routes answer `410` with `{"error":"issue was deleted"}`, or today's `404`. `cz`
  prints the sentence.
- Every tab and sub-route of an item gives the same answer as its page.

### Requests (Q8, Q10, Q11, Q14)

- `repo_contribution_levels.deletion_requests`, true by default. **Settings → Contributions → Deleting**: "Authors can
  ask" or "Administrators only". The settings file carries it as `contributions.deletion_requests`.
- The author gets **Request deletion** with an optional reason of up to 500 characters. An account that claimed an
  imported record is its author. Someone who can manage deletes directly. A banned person can't ask, which
  `ContributionService.CheckBan` decides, and an author must still be able to see the item.
- The item stays visible. Only its author and administrators see that a request waits. The dialog tells the author to
  blank the title and text, and to delete their comments, if it is urgent.
- `deletion_requests`: `repo_id`, `kind`, `number`, `requested_by`, `reason`, `state` (`waiting`, `declined`),
  `decided_by`, `answer`, dates. One row for each item.
- **Approve** is the deletion dialog, and removes the request, whose reason may hold what is being deleted. Deleting the
  item without looking at the request approves it too.
- **Decline** takes an optional answer. It is final for that item: the author can't ask again, and reads so.
- **Withdraw** removes the row, and the author may ask again.
- Turning the setting off stops new requests. Waiting ones can still be decided or withdrawn.
- Notifications: `deletion_requested` to everyone who can manage, except the author; `deletion_approved` and
  `deletion_declined` to the author. They name the repository and the number, never the title or the reason. The author
  isn't told which administrator decided, as on the page of a deleted item. A deletion nobody asked for notifies nobody.
- Settings → Contributions lists the waiting requests, with a count, and links to each item.

### Several at once (Q12)

- **Delete** in the selection bar of the issue and pull request lists, for people who can manage. Up to 100, as for the
  other actions. The dialog lists every title, and asks to type how many.
- Items are deleted one by one, each in its own transaction. The result names the ones that failed.
- Stack members are taken from the top down, so that nothing is restacked onto a branch whose pull request goes next.

### Webhooks (Q16)

- `issues` and `pull_request` get the action `deleted`, with `id` and `number` of the item and the repository, and no
  title, state or branch. A pull request on a private branch and a private issue send nothing, as for
  their other events. `fix/private-issue-webhooks` adds the check for issues in the service layer: the `deleted` dispatch
  goes through it, and whichever of the two merges second joins them. That fix may also erase stored deliveries about
  private issues; the backfill below copes with rows that are gone.
- Discussions have no webhook events, so they send nothing.
- `webhook_deliveries` gets `subject_kind` and `subject_number`, filled from the stored payloads by the migration, so
  that the purge finds them without searching text.

### Audit

`issue.delete`, `pull.delete`, `discussion.delete`, with the number and the author's username, and for a merged pull
request the merge commit and who approved. `deletion.request`, `deletion.withdraw` and `deletion.decline` with the
number. A hidden item is masked as private branches are.

### Data

Migration 219 (check the number after every merge of `main`): `deleted_conversations`, `deletion_requests`,
`repo_contribution_levels.deletion_requests`, `repositories.strict_commits_since`,
`webhook_deliveries.subject_kind` and `subject_number`, and the three notification types.

### Lifecycle

- **Rename, transfer, archive:** records and requests stay. **Fork, template copy:** none.
- **Account deletion:** `deleted_by` becomes null; the person's waiting requests go.
- **Backup:** a restore from before the deletion brings the item back. The docs say so.

## Testing Decisions

- A marker string goes into every field of one item of each kind: title, text, comments, reviews, line comments, a
  reply, an image, a commit, a Run's log, a cache and an artifact. After the deletion a test searches every text column
  of the database, every route of the router as an administrator, the search, feed, notifications, a new export and the
  object storage for it.
- The answer for a hidden item is compared byte for byte with a number never used, for a visitor, a reader and a writer,
  in the frame of `TestPrivateBranch_NoRouteLeaksIt`.
- The next number is not reused, for each kind, when the newest item is deleted.
- A comment posted while its issue is being deleted leaves no feed entry, notification or delivery.
- A failed object delete is done by the sweep.
- Deleting the bottom, middle and top of a Stack leaves the others as closing does.
- A fork's commit opens by its address before the deletion and not after it, and one on a branch still opens.

## Out of Scope

- Restoring a deleted item
- Deleting everything one person wrote, and deleting several discussions at once
- Deleting through the API or `cz`
- Hiding an item while its request waits
- Removing commits from branches or from disk

## Decisions

Answered by the user in the stream's thread on 2026-12-28.

1. Administrators delete. Authors don't, but see 8.
2. Gone at once; the typed number is the guard.
3. Merged pull requests too, with a warning; the audit log keeps the merge commit and the approvers.
4. The old address says "deleted" if readers could see the item, and is missing otherwise.
5. An open pull request is deleted directly, and leaves its Stack as when it is closed.
6. A pull request's Runs, logs and artifacts go with it.
7. Commits that nothing else holds are blocked at once, by the rule private branches already use.
8. The user's own addition: a repository setting for whether authors may ask, with an administrator deciding.
9. The twelve remaining points were put to the user as a list and accepted as written.
10. Authors can ask by default, in existing repositories too.
11. An item stays visible while its request waits. The author hears only about a request of their own.
12. Deleting several issues or pull requests at once is in this release.
13. Browser only: no API route, token scope or `cz` command.
14. An author asks once for each item; a decline is final.
15. Finished account exports expire by themselves.
16. Webhooks send `deleted` with the number only, and stored deliveries about the item are erased.
