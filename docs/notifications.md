# Notifications

In-app notifications for activity on issues, PRs and discussions you opened, @-mentions of you, and repositories you
watch, with optional email delivery (see [Email](#email)).

## Notification Types

| Type                   | Triggered when                                                                                         |
| ---------------------- | ------------------------------------------------------------------------------------------------------ |
| `issue_comment`        | Someone comments on an issue you opened                                                                |
| `pr_comment`           | Someone comments or replies on a PR you opened, on its Conversation or in a review thread              |
| `issue_closed`         | Someone closes an issue you opened, by hand or with a closing keyword in a merged PR or pushed commit  |
| `issue_reopened`       | Someone reopens an issue you opened                                                                    |
| `pr_merged`            | Someone merges a PR you opened                                                                         |
| `pr_closed`            | Someone closes a PR you opened                                                                         |
| `pr_review`            | Someone submits a review on a PR you opened; one per submit, whatever its comments                     |
| `mention`              | Someone @-mentions you, or a team you're on, in a comment                                              |
| `discussion_reply`     | Someone replies to a discussion you started                                                            |
| `repo_transfer`        | Someone wants to transfer a repository to you; links to `/repos/transfers`                             |
| `secret_alert`         | A secret scan recorded findings in a repo you manage; a backfill is one digest per repo                |
| `secret_allowed`       | Another manager allowed a flagged secret to be pushed                                                  |
| `token_revoked`        | The instance auto-revoked your access token after it appeared in a repo                                |
| `review_requested`     | Someone requests your review on a PR, or your team's, from the sidebar or the new-PR form              |
| `assigned`             | Someone assigns you to an issue or PR, including CODEOWNERS auto-assignment on API-created PRs         |
| `run_failed`           | A CI Run you triggered fails, or one fails in a repo you watch with `notify_run_failures` on           |
| `deployment_review`    | A deployment waits for your decision, as a reviewer of its environment or a member of a reviewing team |
| `mirror_failed`        | A mirror you manage fails to sync after its last sync succeeded                                        |
| `auto_merge_disabled`  | Someone's merge-method settings change turned off the auto-merge you armed on a PR                     |
| `followed`             | Someone starts following you; links to their profile                                                   |
| `branch_invite`        | Someone puts you on the invite list of a private branch; links to the branch                           |
| `contributor_approved` | Someone puts you on a repository's approved list, you can't write there and a level uses the list      |
| `deletion_requested`   | An author asks for their issue, PR or discussion to be deleted in a repo you manage                    |
| `deletion_approved`    | An administrator deleted what you asked them to delete                                                 |
| `deletion_declined`    | An administrator declined your request                                                                 |
| `pr_opened`            | (type reserved; not currently auto-fired)                                                              |

The three secret types go through `NotifySecretAlert`, `NotifySecretAllowed` and `NotifyTokenRevoked`
(`notification_service_secret.go`). Managers come from `RepoService.ListManagers`: the owner (an org's owners for an org
repo), `admin` collaborators and members of a team granted `admin`, the `CanManage` set minus a superadmin in admin
mode. `secret_allowed` skips the allowing user. With no acting user, `secret_alert` and `token_revoked` set each
recipient as their own actor (`notifications.actor_id` is NOT NULL). Text and email carry the secret type and alert
number, never the masked hint. Audit actions `secret_scan.close`, `secret_scan.reopen`, `secret_scan.allow` and
`token.auto_revoke` are recorded by the callers, with `service.SecretScanAudit` building the target name and metadata.

An [import](./repo-import.md) creates no notifications and no subscriptions. Someone who claims an imported issue or
pull request is notified of later replies like any author.

Notifications are never created when `actorID == authorID` (self-actions are silent), which covers the comment-only
review a PR's author may leave on their own PR; the author cannot approve or request changes (`ErrOwnPullVerdict`), nor
can the account offered the name of its [Outside author](./repo-import.md#outside-authors). Every notification,
watchers' copies included, is created only if its recipient can read the repo at that moment (`RepoService.CanRead`), so
watching a repo or having opened the issue, PR or discussion stops counting once the user is removed as a collaborator,
removed from the org or demoted from org owner. A row carries its subject's title, so it also skips anyone who can't see
a private issue, a pull request of a [private branch](./private-branches.md) or a Run of one
(`NotificationStore.SubjectVisible`). `CommentService` records an @-mention under the same rules. The exception is
`repo_transfer`: its recipient can't read a private repo until they accept it. See
[below](#rows-hidden-after-access-is-lost) for access lost later.

`contributor_approved` goes through `NotifyContributorApproved`, for accounts newly added in Settings or by a settings
file ([contributions](./contributions.md#approved-contributors)).

The three deletion types ([deleting](./deleting.md#requests)) carry the kind and the number, never the title, the reason
or the answer. The two that go to the author don't say who decided, and set no `subject_kind`, because the deletion
takes every notification that names the item with it.

`review_requested` and `assigned` go through `NotifyReviewRequested` and `NotifyAssigned`, called by
`PullReviewService.RequestReviewers` and `AssigneeService.AddToIssue` / `AddToPull` (both wired with
`WithNotifications`) with the acting user. They fire only when a row is inserted, so requesting or assigning someone
again sends nothing, and a reviewer with a submitted review is not re-requested. Like a mention they are addressed to
the user: they skip the actor (self-requests and self-assignments are silent) but ignore a mute. A review request also
skips the pull request's author. Neither changes the inbox reason filters, which already match current review requests
and assignments.

`run_failed` and `mirror_failed` (`notification_service_failures.go`) are system events sent through `notifySystem`.
`NotifyRunFailed` runs from `WorkflowRunService.WithCompleted` when a Run's final status is `failure` (not `cancelled`).
Its recipients are the Run's `trigger_user_id` and the repo's `watching` watchers whose `users.notify_run_failures` is
on (`WatchStore.ListRunWatchers`, off by default, set on `/settings#notifications`). The title is the workflow name and
branch. `NotifyMirrorFailed` tells the repo's managers when `MirrorStore.RecordFailure` returns a failure count of 1, so
a mirror that keeps failing through its backoff sends one notification until a sync succeeds again; the title is the
sync error. Neither names a thread, so their inbox rows can't be unsubscribed from. Superadmins see every mirror's
failure streak at `/admin/mirrors` ([repo-mirrors](./repo-mirrors.md)).

`branch_invite` goes through `NotifyBranchInvite`, called by `InviteListService` for each person who is added to a list,
by an invite or because they had pushed to a branch that becomes private. Inviting somebody again sends nothing. Its
subject is the list, and the row names the first branch on it.

`deployment_review` goes through `NotifyDeploymentReview` in the same file, once per environment and attempt of a Run.
It skips reviewers who started the Run where the environment stops them from approving it.

`followed` goes through `NotifyFollowed`, called by `FollowService.Follow` (wired with `WithNotifications`) only when it
inserts a follow row: following someone again sends nothing, while unfollowing and following again sends a new one. It
skips the actor, though a self-follow is refused before that. It is the one type that names no repository:
`notifications.repo_id` is NULL (0 in `model.Notification`) and the repo name fields are empty, so it skips the
`CanRead` check, the inbox groups it under a "People" heading, the Repository menu leaves it out and the digest always
includes it. It names no thread either, so it can't be saved or unsubscribed from, and its email offers the all-email
unsubscribe link.

### Rows hidden after access is lost

Both rules apply again on every read, so losing access to a private repo or an invite to a private branch, or an issue
or a branch made private later, hides the older rows. Hiding deletes nothing: the rows come back as they were if the
access does, unless the retention sweep took old read ones first. In `notification_store.go`, `subjectVisible` is the
rule for private issues and for pull requests, Runs and invites of private branches, `repoVisible` the repository rule
(`readableBy`), and `inboxVisible` joins them. The inbox list, its counts, the header badge, the Repository menu and
"Select all" use `inboxVisible`, and the mark-read, save and unsubscribe actions skip hidden rows, so "Mark all as read"
leaves them unread. Any new query that reads a user's notifications needs it too.

These rows stay without read access:

- a row that names no repo (`followed`);
- a `repo_transfer` while its transfer is still offered to the user. Once it is declined, withdrawn or expired, the row
  follows the repository rule;
- a `token_revoked`, in the inbox only: the token is the user's own, and they need to know it stopped working. The
  digest leaves it out.

A superadmin's inbox follows their ordinary access, in admin mode too, like the other SQL list filters
([admin mode](./access-control.md#admin-mode)).

## Who is notified

Comments, reviews, state changes and discussion replies go through `NotificationService.notifyThread`. The recipients
are the thread's author, its `subscribed` rows (see `ThreadSubscriptionService`) and, except for discussion replies, the
repo's non-ignoring watchers. It drops the actor, users with a `muted` row on the thread, and anyone who can't read the
repo. A subscriber needn't watch the repo, and an `ignoring` watcher who subscribed to the thread is still notified. An
author with no row, such as one on a thread that predates subscriptions, is still notified; a muted author is not.

Discussion replies never reached watchers, so they still don't: author and subscribers only. A threaded reply needs no
rule of its own: posting a reply subscribes its author, so whoever wrote the reply being answered is already a
subscriber and gets `discussion_reply`, unless they muted the discussion.

`NotifyMention` ignores a mute. After creating the notification it calls `SubscribeOnMention`, which flips the row to
`subscribed`. A mention for a user who can't read the repo creates neither.

A mention stores the issue or pull request title, which `CommentService` looks up when the comment mentions someone.
Discussion replies send no mentions. Mentions stored before titles were recorded name the thread by kind and number
instead ("Issue #4") in the inbox, and their email says "mentioned you in issue #4" without a title.

A failure to list muted users or subscribers is logged and the fan-out is skipped, rather than notifying someone who
muted the thread.

## Auto-subscribe

Taking part in a thread subscribes you to it through `ThreadSubscriptionService.AutoSubscribe`, which inserts only if
you have no row: the first reason is kept and a mute is never undone.

| Action                                           | Service                                                                                             | Reason           | Who                         |
| ------------------------------------------------ | --------------------------------------------------------------------------------------------------- | ---------------- | --------------------------- |
| Open an issue, PR or discussion                  | `IssueService.Create`, `PullService.Create`, `DiscussionService.Create`                             | `author`         | the author                  |
| Comment on an issue or PR, reply to a discussion | `CommentService.CreateForIssue` / `CreateForPull` / `ReplyForPull`, `DiscussionService.CreateReply` | `comment`        | the commenter               |
| Publish a line comment or reply                  | `PullLineCommentService.Create`                                                                     | `comment`        | the commenter               |
| Submit a PR review                               | `PullReviewService.SubmitReview`                                                                    | `review`         | the reviewer                |
| Assign someone                                   | `AssigneeService.AddToIssue` / `AddToPull`                                                          | `assign`         | the assignee, not the actor |
| Request a review                                 | `PullReviewService.RequestReviewers`                                                                | `review_request` | the reviewer, not the actor |

Each service gets the subscriber through `WithThreadSubscriptions`; without it nothing is recorded. A failed write is
logged and the request still succeeds. Mentions subscribe through `NotifyMention` instead. Threads that existed before
the feature get no rows.

## Sidebar control

The issue, PR and discussion sidebars show a Notifications section, on a PR just its button, to logged-in viewers
(`fragments.ThreadSubscription`, built from `view.ThreadSubscriptionData`). It shows `ThreadSubscriptionService.Status`:
a Subscribe or Unsubscribe button, a "Muted" pill and a reason line. The button calls
`PUT .../{issues|pulls|discussions}/{number}/subscription` (`setThreadSubscription`), which calls `Set` and swaps the
section in place. Subscribe writes `subscribed/manual`; Unsubscribe writes `muted`, even for a user who only watches the
repo. The control never touches the repo watch, which is only changed from the repo page's Watch control.

## Thread kind

`notifications.subject_kind` is `issue`, `pull` or `discussion`: the kind of thread `subject_id` numbers, since the
number alone doesn't say. Every `Notify*` call sets it except `NotifyRepoTransfer`, `NotifyFollowed`, `NotifyRunFailed`
and `NotifyMirrorFailed`, which leave it NULL. Migration 115 backfilled older rows from `type`, and mentions from the
section of `subject_url`; a mention whose URL names no section stays NULL. `model.Notification.SubjectKind` is empty for
NULL.

## Email

Sent only when SMTP is configured. Users set these on `/settings#notifications` (saved by POST
`/settings/notifications`); they never affect in-app notifications.

| `users` column        | Effect                                                                                                                          |
| --------------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| `email_notifications` | Master switch; off means no email at all                                                                                        |
| `email_digest`        | `immediate` (one email per notification addressed to you), `daily` / `weekly` (digest at 08:00 UTC, weekly on Mondays), `never` |
| `notify_mention`      | Off suppresses email for `mention`                                                                                              |
| `notify_pr_review`    | Off suppresses email for `pr_review`                                                                                            |
| `notify_run_failures` | On sends `run_failed` for every failed Run in a watched repo, not only the user's own; in-app and email alike                   |

`wantsEmail(user, type, digestMode)` in `internal/service/email_service.go` decides per notification, and says no for a
[suspended account](./access-control.md#suspended-accounts): `EmailService.SendNotification` calls it with `immediate`,
and `NotificationService.ListUnreadForDigest` calls it with the digest mode. The digest job (`DigestService` in
`internal/service/digest_service.go`) first narrows users with `UserStore.ListUsersForDigest`, whose SQL repeats the
master-switch and digest-mode check. Every instance runs it at 08:00 UTC; before sending, it claims the slot in
`users.last_digest_at`, so each user gets one digest however many instances run. The claim comes before the send, so a
failed send skips that user's digest for the slot. Failures are logged at `ERROR` and counted in
`cloudzilla_email_digests_total{result="error"}`.

Immediate email goes to the notification's direct recipient (the subject's author, or the mentioned user) and to users
with a `subscribed` row on the thread. Watchers without a row get in-app copies of issue/PR notifications; those are
never emailed immediately, but digests draw from all unread notifications, so daily/weekly users also get watched-repo
activity, and `notify_pr_review` filters watched-repo reviews there too. The digest re-checks read access
(`NotificationStore.ListUnreadReadable`) and leaves out the rows described in
[Rows hidden after access is lost](#rows-hidden-after-access-is-lost).

### Headers, footer and unsubscribe

`EmailService.WithLinks(baseURL, secret)` makes notification and digest links absolute and signs their unsubscribe
links; `NotificationService.WithUnsubscribeLinks` must get the same secret (both use `auth.jwt_secret`). Every message
gets a `Date`, and the subject is RFC 2047-encoded; header values are kept to one line. A notification email also gets:

- `Message-ID` unique per notification, and, when it names a thread, `In-Reply-To` and `References` set to
  `<repo-{repo id}/{kind}/{number}@{host}>`, so mail clients group a thread's email. The repo ID survives a rename.
- `List-ID` naming the repo, and RFC 8058's `List-Unsubscribe` with `List-Unsubscribe-Post: List-Unsubscribe=One-Click`.
- A footer linking to the subject, the unsubscribe link ("Mute this thread", or "Unsubscribe from all notification
  email" when no thread is named) and `/settings#notifications`.

Digests carry the footer and an all-email unsubscribe link. The token (`notification_unsubscribe.go`) is an HMAC-signed
`user.repo.kind.number` and never expires: a mail app may offer it months later, and the most a leaked one can do is
mute one thread or turn off one user's email. A thread token writes a `muted` row; an all-email token turns off
`email_notifications` and keeps the per-type toggles.

`GET /notifications/unsubscribe/{token}` shows a confirm page (`pages.Unsubscribe`), since mail scanners fetch every
link with GET. `POST` to the same path applies it, for the page's button and for mail providers' one-click POSTs, which
carry no session: the CSRF middleware skips that path, and a bad token renders the invalid state with a 404.

## Unread Count in Navbar

`basePage()` calls `NotificationService.CountUnread` on every page render and passes the count as
`BasePage.UnreadNotifCount`. Templates show a badge next to the Notifications link. It counts threads with an unread
notification, the number the inbox shows as Unread, not unread rows.

## Pages & API

| Route / Endpoint                          | Auth          | Description                                                                                                                                                                                                      |
| ----------------------------------------- | ------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| GET `/notifications/unsubscribe/{token}`  | Optional      | Confirm muting the token's thread, or turning off notification email ([Email](#headers-footer-and-unsubscribe))                                                                                                  |
| POST `/notifications/unsubscribe/{token}` | None, no CSRF | Apply the token; mail providers POST here for one-click unsubscribe                                                                                                                                              |
| GET `/notifications`                      | Required      | Inbox, 25 thread groups per page: `?filter=inbox\|unread\|read\|saved`, `?reason=mention\|review_requested\|assigned\|subscribed`, `?repo=owner/name`, `?q=` (search text), `?page=N` (clamped to the last page) |
| PATCH `/api/v1/notifications/{id}`        | Required      | Mark single notification as read (HTMX-aware)                                                                                                                                                                    |
| POST `/api/v1/notifications/read-all`     | Required      | Mark all notifications as read (HTMX-aware)                                                                                                                                                                      |
| GET `/api/v1/notifications/unread-count`  | Required      | Returns `{"count": N}` JSON                                                                                                                                                                                      |
| POST `/api/v1/notifications/done`         | Required      | Mark the notifications in repeated form field `ids` as read (at most 100; other users' ids are ignored)                                                                                                          |
| POST `/api/v1/notifications/unread`       | Required      | Mark the notifications in `ids` unread (same limits)                                                                                                                                                             |
| POST `/api/v1/notifications/save`         | Required      | Save the thread behind each notification in `ids` (same limits); a saved thread's notifications survive the retention sweep                                                                                      |
| POST `/api/v1/notifications/unsave`       | Required      | Remove the saved mark from those threads                                                                                                                                                                         |
| POST `/api/v1/notifications/unsubscribe`  | Required      | Mute the thread behind each notification in `ids` and mark that thread's unread notifications read (other users' ids are ignored)                                                                                |

The mark-read and bulk endpoints take the same `?filter`, `?reason`, `?repo`, `?q` and `?page`, and their HTMX responses
swap `pages.NotificationsInbox` into `#notifications-view`, so the view stays on the caller's page.

Each row has a checkbox, the actor's avatar and, on hover or focus, Mark as read (Mark as unread on a read row) and
Unsubscribe buttons; ticking rows swaps the list header for a bulk bar. Unsubscribe mutes the notification's thread
(`NotificationService.MuteThreads`) and never touches the repo watch, which only the repo page's Watch control changes.
It writes one `muted` row per distinct thread among the caller's own selected notifications, using `subject_kind` and
`subject_id`, then marks every unread notification on those threads read, selected or not, so they leave the unread
filter and the email digest; a muted thread creates no new ones. Mark as read marks the selected group and its older
thread notifications read; newer arrivals remain unread. Mark as unread flips only the row's newest notification back,
so the row returns with one unread. Every row has the button (tooltip "Unsubscribe: mute this thread. Repo watch
unchanged."), but it is disabled on `repo_transfer` rows and on rows with no `subject_kind`, which name no thread.
Unmuting is the thread sidebar's Subscribe button. The inbox says "read" everywhere (header, selection bar, shortcuts,
tooltips); the row stays in the inbox and moves to the Read filter. The endpoint keeps its `done` name.

Read notifications leave the Read filter for good once they are older than `retention.read_notifications` (90 days by
default, counted from creation), when the daily retention sweep deletes them; unread ones are kept, and so are those on
a [saved thread](#saved-threads). See [configuration](./configuration.md#retention).

Ticking every row on a page offers "Select all N threads", which sends `all=1` with the bulk request. The server then
ignores `ids` and acts on every inbox row matching the request's filter, found with `NotificationService.MatchingIDs`
(one newest id per thread) and applied in chunks of 1000.

The search bar above the list is the shared filter bar ([list-pattern](./list-pattern.md)): free text matches the
subject title, repository or actor name (case-insensitive substring), a Reason menu and a Repository menu set `reason:`
and `repo:`, and `is:saved`, `is:unread` and `is:read` pick a sidebar tab. `store.NotifFilter` carries the state,
reason, repo and text; the form's GET (`?f=` and `?q=`) redirects to the canonical `?filter&reason&repo&q` address.
Counts in the sidebar follow the reason, repo and text but not the tab. With a filter on, the open tab shows "N of M"
and the others only N, so all four fit a phone. Below `lg` the bulk bar's actions are icons, and below `md` the
sidebar's settings link moves beside the page title. "Mark all as read" is hidden under any filter.

Notifications are grouped by thread before pagination, then displayed under their repo. Reason filters match mentions or
current review requests, assignments, and subscriptions. The inbox supports `j`/`k` navigation, `e` to mark read, `u` to
mark unread, `x` to select, and `?` for the shortcut list. A row shows `subject_title` when set, with the "@actor did X"
text beside it; an untitled mention shows its kind and number instead, and repo transfers and other rows created before
migration 112 show only the action text.

## NotificationService (`internal/service/notification_service.go`)

- `ListPage(ctx, userID, f store.NotifFilter, page)` → `(NotificationPage, error)` — one page plus the
  inbox/unread/read/saved counts the sidebar shows and the Repository menu's choices
- `List(ctx, userID)` → `([]Notification, error)` — newest 50
- `ListUnreadForDigest(ctx, u, mode)` → `([]Notification, error)`
- `MarkDone(ctx, userID, ids)` → `error` — mark read; ids that aren't the user's are ignored
- `MarkUnread(ctx, userID, ids)` → `error` — ids that aren't the user's are ignored
- `MatchingIDs(ctx, userID, f store.NotifFilter)` → `([]int64, error)` — newest id of every inbox row, all pages
- `MuteThreads(ctx, userID, ids)` → `error` — see [Pages & API](#pages--api); needs `WithThreadSubscriptions`
- `CountUnread(ctx, userID)` → `(int, error)` — threads with an unread notification, the inbox's Unread count
- `MarkRead(ctx, id, userID)` → `error`
- `MarkAllRead(ctx, userID)` → `error`
- `NotifyIssueComment(ctx, repo, issue, actorID, actorName)` — call from `CreateIssueComment` handler
- `NotifyPRComment(ctx, repo, pr, actorID, actorName)` — call from `CreatePullComment` handler and from
  `PullLineCommentService.Create`: a published single line comment or thread reply reaches the same recipients as a
  conversation comment. A pending comment notifies no one; its review's `pr_review` covers it
- `NotifyIssueStateChange(ctx, repo, issue, actorID, actorName)` — call from `UpdateIssue` handler; `IssueCloser` calls
  it for each issue a closing keyword closes, with the merger or pusher as actor
- `NotifyPRStateChange(ctx, repo, pr, actorID, actorName)` — call from `UpdatePull` handler
- `NotifyPRReview(ctx, repo, pr, actorID, actorName)` — sent by `PullReviewService.SubmitReview` (wired with
  `WithNotifications`), once per submit however many pending comments it publishes
- `NotifyDiscussionReply(ctx, repo, discussion, actorID, actorName)` — call from `CreateReply` handler; author and
  subscribers only
- `WithThreadSubscriptions(svc)` — builder; without it no thread rows are consulted
- `NotifyMention(ctx, repo, actorID, actorName, mentionedUserID, kind, subjectNumber, subjectURL, subjectTitle)` —
  called by `CommentService` for each readable @-mention in a new issue/PR comment, and for each readable member of a
  mentioned `@org/team` (see [organizations](./organizations.md#teams)); `kind` is `model.ThreadKindIssue` or
  `ThreadKindPull`
- `NotifyFollowed(ctx, followeeID, followerID, followerName)` — sent by `FollowService.Follow` when a follow row is
  inserted; no repository, no thread
- `NotifyRepoTransfer(ctx, transfer)` — call from `TransferRepo` handler when the transfer awaits its recipient;
  `SubjectID` is the transfer ID. It skips the `CanRead` check, since the recipient can't read a private repo until they
  accept

Handlers run the `Notify*` calls in a goroutine with `context.WithoutCancel(r.Context())`: net/http cancels the request
context as soon as the handler returns, which would abort the inserts and the email.

## Saved threads

A star on an inbox row keeps the thread for later. It is stored in `saved_threads`, keyed by user and thread (`repo_id`,
`subject_kind`, `subject_id`), so later notifications on a saved thread are saved too, and
`NotificationStore.DeleteReadBefore` skips every notification whose thread is saved. A row that names no thread
(`repo_transfer`, system events) can't be saved, as it can't be unsubscribed from; its Save button is disabled. The
sidebar's **Saved** item lists saved threads, read or unread (`?filter=saved`), and the selection bar shows Unsave in
place of Save only when every selected thread is saved. `s` toggles Save on the focused row. Save is per user and
touches neither the thread subscription nor the repo watch.
