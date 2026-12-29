# Webhooks

Webhooks let repo owners receive HTTP POST callbacks when events occur in a repository, and organization owners receive
them for every repository the organization owns.

## Supported Events

- `push` — fired when commits are pushed to a branch (HTTP or SSH receive-pack, or a pull mirror's sync) or committed in
  the browser (new file, edit, rename, delete, profile README, applied suggestion). See [below](#push)
- `issues` — fired on issue create, close, reopen, including closes by a closing keyword in a merged PR or a pushed
  commit (see [pr-merge](./pr-merge.md#closing-issues)), which fire on the issue's repo. A closed issue's `issue` has
  `close_reason`, `completed` or `not_planned`. Deleting one sends `deleted` (see
  [below](#deleted-issues-and-pull-requests))
- `pull_request` — fired on PR create, close, merge, `synchronize` when a push moves its head branch (see
  [below](#pull_request-synchronize)), delete (see [below](#deleted-issues-and-pull-requests)), the stack actions (see
  [below](#pull_request-stack-actions)), and `review_requested` or `review_request_removed` (see
  [below](#pull_request-review_requested-and-review_request_removed)). The payload's `pull_request` has `head_branch`,
  `base_branch` and `head_sha`, and `head_repo` (`id`, `full_name`, `fork: true`) when the head branch is in another
  repository. A fork pull request fires the base repository's hooks only; a push to the fork fires the fork's own `push`
  hooks
- `issue_comment` — fired when a comment is posted on an issue's or a pull request's conversation (see
  [below](#issue_comment)). Off unless selected
- `create` and `delete` — fired when a branch or tag is created or deleted, by a push or on the branches and tags pages
  (see [below](#create-and-delete)). Off unless selected
- `repository` — fired when the repository is renamed or transferred (see [below](#repository)). Off unless selected
- `workflow_run` — fired once when a CI Run reaches a final status: success, failure or cancelled (see
  [below](#workflow_run))
- `release` — fired when a release is published, with `action: "published"` and the release's `id`, `tag_name`, `name`,
  `is_prerelease` and `is_draft`. Off unless selected, like `workflow_run`
- `pull_request_review` — fired when a review is submitted (see [below](#pull_request_review)). Off unless selected
- `ping` — sent once to a hook when it is created, whatever its events (see [below](#ping))

There is no event for secret scanning: alerts reach admins as [notifications](./notifications.md), not webhooks (see
[secret-scanning](./secret-scanning.md#notifications-and-audit)).

Nothing is sent for a private issue: not when it is opened, closed, reopened or deleted, and not for its comments, to
organization webhooks either. Up to v0.13.0 these were sent like any other. `refuseHiddenIssue` reads the `issue` object
of the payload in `Dispatch`, in the retry worker and on manual redelivery, so a new event about an issue is covered as
long as it carries that object. An issue that no longer exists counts as private, and a failed lookup sends nothing.
Only [`deleted`](#deleted-issues-and-pull-requests) is about an item that is gone: for it the check asks
`deleted_conversations` whether everybody who reads the repository could see the item.

A stored delivery is checked again before a retry or a redelivery (`refuseStored`), for its pull request too, which may
have become private since. A waiting retry is dropped, and a redelivery gets a 422. The delivery stays in the log until
[retention](#delivery) removes it.

That check covers the issue and the pull request only. A stored `push`, `create`, `delete` or `workflow_run` delivery is
not checked against a branch made private later, nor a comment's delivery against the comment being deleted. A first
delivery waiting in the queue is dropped when its issue, pull request or Run was deleted, but isn't checked for having
become private.

Nothing is sent for a [private branch](./private-branches.md) or its pull requests, to organization webhooks either.
Making the branch visible sends `create` for it, and merging a private pull request into a visible branch sends one
`push` for that branch.

## The repository object

Every payload built from a repository carries the same `repository` object:

```json
{
  "id": 12,
  "name": "app",
  "full_name": "acme/app",
  "owner": { "name": "acme", "type": "Organization" },
  "private": false,
  "default_branch": "main"
}
```

`owner.type` is `User` or `Organization`. `full_name` and `owner` change on a rename or transfer; `id` never does, so a
receiver should key on it. A `release` payload's `repository` has `id`, `name`, `full_name` and `owner.name` only.

## push

One delivery per branch the push updated or created; a branch deletion sends `delete` instead, and a tag push sends only
`create` or `delete`.

```json
{
  "ref": "refs/heads/main",
  "before": "9c2e1d0…",
  "after": "0cfa3e4…",
  "created": false,
  "commits": [
    {
      "id": "5b1a7c2…",
      "message": "Add cache\n\nLong description.",
      "timestamp": "2026-12-11T09:30:00Z",
      "author": { "name": "Alice", "email": "alice@example.com" }
    }
  ],
  "total_commits": 1,
  "head_commit": { "id": "0cfa3e4…", "…": "…" },
  "pusher": { "name": "alice" },
  "repository": { "id": 12, "name": "app", "full_name": "alice/app", "…": "…" }
}
```

`before` is forty zeros when `created` is true. `commits` lists, oldest first, at most 20 of the commits the update
added; `total_commits` counts them all, up to 2048 (a new branch counts its history). `head_commit` is the last of
`commits`, and is absent when the update added none (a branch moved back). A pull mirror's sync has an empty
`pusher.name`.

## pull_request synchronize

Sent to the hooks of a pull request's base repository, with `action: "synchronize"`, when a push moves the PR's head
branch: in the same repository, or in a fork the PR comes from. It goes to hooks that subscribe to `pull_request`, after
the new head reaches the base, and adds `before` and `after`:

```json
{
  "action": "synchronize",
  "before": "9c2e1d0…",
  "after": "0cfa3e4…",
  "pull_request": { "number": 3, "head_branch": "cache", "base_branch": "main", "head_sha": "0cfa3e4…", "…": "…" },
  "repository": { "id": 12, "full_name": "alice/app", "…": "…" }
}
```

## pull_request stack actions

Sent when a pull request's place in a Stack changes ([stacked-prs](./stacked-prs.md)):

| `action`        | Sent when                                        | Adds                                                      |
| --------------- | ------------------------------------------------ | --------------------------------------------------------- |
| `stacked`       | It joined a Stack                                | `stacked_on`, the number of the pull request below        |
| `unstacked`     | It was closed, or its Stack dissolved            |                                                           |
| `base_changed`  | The one below merged or closed                   | `before` and `after`, base branch names                   |
| `restacked`     | The server rewrote its branch onto the one below | `before` and `after`, head commits; `synchronize` follows |
| `needs_restack` | The server couldn't, so its author must          | `reason`                                                  |

```json
{
  "action": "base_changed",
  "before": "scopes-table",
  "after": "main",
  "pull_request": { "number": 341, "head_branch": "scopes-api", "base_branch": "main", "…": "…" },
  "repository": { "id": 12, "full_name": "alice/app", "…": "…" }
}
```

## pull_request review_requested and review_request_removed

Sent with `action: "review_requested"` when a user or a team is asked to review a pull request, and
`action: "review_request_removed"` when that request is withdrawn. They cover the reviewer picker, `POST` and
`DELETE .../pulls/{n}/reviewers`, reviewers chosen on the new pull request form and the teams a CODEOWNERS line requests
when the pull request opens. There is one delivery per user or team; asking again for someone already requested, or
withdrawing a request that isn't there, sends nothing. The payload is the `pull_request` event's, plus the one the
request names:

```json
{
  "action": "review_requested",
  "requested_reviewer": { "id": 7, "username": "bob" },
  "pull_request": { "number": 3, "head_branch": "cache", "base_branch": "main", "head_sha": "0cfa3e4…", "…": "…" },
  "repository": { "id": 12, "full_name": "acme/app", "…": "…" }
}
```

A team request carries `"requested_team": { "id": 4, "slug": "core", "name": "Core Team", "org": "acme" }` instead of
`requested_reviewer`.

## issue_comment

Sent with `action: "created"` when a comment or a reply is posted on an issue's or a pull request's conversation,
through the page or `POST /api/v1/repos/{owner}/{repo}/{issues,pulls}/{n}/comments`. The payload has `issue` or
`pull_request`, never both; each is the object of the `issues` or `pull_request` event. Review comments on diff lines
arrive with their review in `pull_request_review`, and editing or deleting a comment sends nothing.

```json
{
  "action": "created",
  "comment": {
    "id": 88,
    "body": "Reproduced on main.",
    "author": { "id": 2, "name": "bob" },
    "created_at": "2026-12-11T09:30:00Z"
  },
  "issue": { "id": 40, "number": 7, "title": "Crash on start", "state": "open" },
  "repository": { "id": 12, "full_name": "alice/app", "…": "…" }
}
```

## Deleted issues and pull requests

[Deleting](./deleting.md) an issue sends `issues`, and deleting a pull request sends `pull_request`, with
`action: "deleted"`. The item has its `id` and `number` only, and no title, state or branch:

```json
{
  "action": "deleted",
  "issue": { "id": 40, "number": 7 },
  "repository": { "id": 12, "full_name": "alice/app", "…": "…" }
}
```

A pull request has `pull_request` in place of `issue`. It is sent once the deletion is committed, so a receiver can
remove its own copy. Several items deleted at once send one delivery each. Nothing is sent for a private issue, a pull
request on a private branch or a discussion.

The stored deliveries about a deleted item are erased with it, waiting retries included, so redelivering one is a 404.
The `deleted` one stays, and is retried and redelivered like any other.

## create and delete

`create` when a branch or tag appears, by a push or on the branches and tags pages; `delete` when one is removed. `ref`
is the short name and `sha` the commit it pointed at (the new target for `create`, the last one for `delete`):

```json
{
  "ref": "v1.0",
  "ref_type": "tag",
  "sha": "0cfa3e4…",
  "sender": { "name": "alice" },
  "repository": { "id": 12, "full_name": "alice/app", "…": "…" }
}
```

`ref_type` is `branch` or `tag`. A new branch pushed with commits also sends its `push`.

## repository

Sent after a rename (`action: "renamed"`) or a transfer (`action: "transferred"`), to the hooks the repository has once
it has moved: an organization hook of the old owner hears nothing, one of the new owner hears the transfer. `changes`
names what was before; the `repository` object is the current one.

```json
{
  "action": "transferred",
  "changes": { "owner": { "from": { "name": "alice" } } },
  "repository": { "id": 12, "name": "app", "full_name": "acme/app", "…": "…" }
}
```

A rename has `changes.repository.name.from`. Renaming an organization sends nothing, though its repositories' later
payloads carry the new `full_name`.

## ping

Sent once to a hook right after it is created on the settings page or through the API, whether or not it subscribes to
anything else, so the endpoint and the secret can be checked. It is signed, recorded and retried like any delivery.

```json
{
  "zen": "Keep it logically awesome.",
  "hook_id": 31,
  "hook": { "id": 31, "events": ["push", "issues", "pull_request"], "active": true },
  "repository": { "id": 12, "full_name": "alice/app", "…": "…" }
}
```

An organization hook's ping has `organization` (`id`, `name`) in place of `repository`.

## workflow_run

Fired after the Run's final status is committed, once per completion: a re-run completes again and fires again. A
workflow file that fails to parse creates a Run that is already failed and fires too. It goes only to hooks whose events
include `workflow_run`, which is off for every existing hook and for new ones that don't ask for it (the default stays
`push,issues,pull_request`); turn it on in the hook's event checkboxes or `PATCH .../hooks/{id}` with
`{"events": "push,workflow_run"}`. The `X-Cloudzilla-Event` header is `workflow_run`.

```json
{
  "action": "completed",
  "workflow_run": {
    "id": 41,
    "number": 7,
    "name": "CI",
    "path": ".cloudzilla/workflows/ci.yml",
    "event": "push",
    "attempt": 1,
    "status": "completed",
    "conclusion": "failure",
    "head_sha": "0cfa3e4…",
    "head_branch": "main",
    "html_url": "https://git.example.com/alice/app/actions/runs/7"
  },
  "repository": { "id": 12, "name": "app", "full_name": "alice/app" }
}
```

`conclusion` is `success`, `failure` or `cancelled`. `event` is `push`, `pull_request`, `schedule` or
`workflow_dispatch`; `head_branch` is the branch or tag name. Signing, retries and the private network guard are the
same as for every event.

## pull_request_review

Fired when a reviewer submits a review, with `action: "submitted"`, to hooks whose events include `pull_request_review`.
It is off for every existing hook and for new ones that don't ask for it; turn it on in the hook's event checkboxes or
`PATCH .../hooks/{id}` with `{"events": "push,pull_request_review"}`. The `X-Cloudzilla-Event` header is
`pull_request_review`. It is sent once per submit, not per comment, and pending comments send nothing until their review
is submitted.

```json
{
  "action": "submitted",
  "pull_request": {
    "id": 9,
    "number": 3,
    "title": "Add cache",
    "state": "open",
    "head_branch": "cache",
    "base_branch": "main"
  },
  "review": {
    "id": 5,
    "state": "changes_requested",
    "body": "See the inline notes.",
    "author": { "id": 2, "name": "bob" }
  },
  "comments": [
    {
      "id": 31,
      "thread_id": 12,
      "path": "cache.go",
      "side": "right",
      "start_line": 38,
      "line": 40,
      "body": "Needs a lock."
    }
  ],
  "repository": { "id": 12, "name": "app" }
}
```

`review.state` is `approved`, `changes_requested` or `commented`: the state that was submitted, so a Comment sent over a
standing Approve reports `commented` although the stored review keeps its verdict. `comments` lists the pending comments
the submit published (empty when there were none); `side` is `left` or `right`, and `start_line` equals `line` for a
comment on one line.

## Delivery

Webhooks are dispatched fire-and-forget (`go s.Dispatch(...)`). Each delivery is recorded in `webhook_deliveries` with
the event name, payload, response code, and any error.

**Renames:** a webhook belongs to the repository id, so it survives a [rename or transfer](./repo-rename.md) and keeps
firing, and the move itself sends a [`repository`](#repository) event. Payloads sent afterwards carry the current
`repository.name`, `full_name` and `owner`; `repository.id` never changes, so a receiver should key on it. Deliveries
already recorded keep the text they were sent with. An organization hook follows the repository's current `org_id`, so a
repo transferred in or out starts or stops reaching it from the next event.

**HMAC signing:** if a secret is configured, requests include `X-Hub-Signature-256: sha256=<HMAC-SHA256>`
(GitHub-compatible).

**Order:** first attempts to one webhook go out one at a time, in the order the events happened, so a pull request
created with reviewers arrives as `opened` before its `review_requested` deliveries. A slow receiver holds back only its
own later deliveries. Each queued delivery re-reads its webhook before it goes out, so one deleted or disabled meanwhile
is skipped and a changed URL or secret applies. Past 1000 waiting deliveries, a webhook's new ones are recorded as due
and sent by the retry worker, out of order. The retry worker skips a webhook that has been deleted or disabled. Retries
are not ordered: a retried delivery can arrive after newer ones.

**Retries:** a delivery that gets no response or a non-2xx (including a 3xx) is retried by the worker in
`cmd/server/main.go` after 1 min, 5 min, 30 min and 2 h, five attempts in all. Manual redelivery
(`POST .../hooks/{id}/redeliver?delivery_id=`) goes through the same path.

**Retention:** deliveries older than `retention.webhook_deliveries` (30 days by default) are deleted by a daily sweep,
except those still due a retry; see [configuration](./configuration.md#retention).

**Private networks:** every attempt — first delivery, retry and redelivery — dials through `dialPublic`
(`internal/service/netguard.go`, shared with repo import). It resolves the host itself, refuses if any address is
loopback, private, link-local, multicast, unspecified, reserved (`0.0.0.0/8`, `192.0.0.0/24`, `198.18.0.0/15`,
`240.0.0.0/4`), CGNAT (`100.64.0.0/10`), or an IPv6 form that can carry one of those (NAT64, 6to4, site-local), and
connects only to the addresses it vetted, so a DNS answer that changes after the check can't swap in a private one.
Redirects are not followed, and `HTTP_PROXY`/`HTTPS_PROXY` are ignored. A refused delivery is recorded as
`<host> resolves to a private network address`, never the address, and isn't retried; a DNS failure is recorded without
the resolver's address. `Create` runs the same check on the URL's current answer and also requires http or https and a
host; the API answers a refused URL with 400 and the reason. `webhook.allow_local_networks: true` turns both checks off,
for endpoints on your own network; it is separate from `import.allow_local_networks`. Webhooks created before this guard
that point at such an address (a Tailscale `100.x` address, say) now fail every delivery with that error until the
setting is on.

## Organization webhooks

A webhook has either a `repo_id` or an `org_id` (`webhooks_one_owner` CHECK); deleting the repository or the
organization cascades to it. An organization webhook receives the same events as a repository one from every repository
the organization owns, including ones created later, with the repository payloads unchanged. `Dispatch` finds them
through the repository's current `org_id` (`WebhookStore.ListForRepoEvents`), so a repository transferred out of the
organization stops firing its hooks and one transferred in starts, with no rows to move. Signing, retries, redelivery
and the private network guard are the repository path's.

Only an organization `owner` creates, lists, edits and deletes them, on the Webhooks section of `/orgs/{org}/settings`
or through `/api/v1/orgs/{org}/hooks` (see below). A repository `admin` can't, and the repository settings page only
says "An organization webhook also fires for this repository", never the URL or secret. The repository endpoints can't
reach an organization hook: each checks `repo_id`.

## API Endpoints

All webhook endpoints are under `/api/v1/repos/{owner}/{repo}/hooks`:

| Method | Path                                                 | Auth      | Description                                                                                                            |
| ------ | ---------------------------------------------------- | --------- | ---------------------------------------------------------------------------------------------------------------------- |
| GET    | `/api/v1/repos/{owner}/{repo}/hooks/`                | CanManage | List webhooks for repo                                                                                                 |
| POST   | `/api/v1/repos/{owner}/{repo}/hooks/`                | CanManage | Create webhook (`url`, `secret`, `events`); 400 for a refused URL                                                      |
| PATCH  | `/api/v1/repos/{owner}/{repo}/hooks/{id}`            | CanManage | Update the event filter                                                                                                |
| DELETE | `/api/v1/repos/{owner}/{repo}/hooks/{id}`            | CanManage | Delete webhook                                                                                                         |
| GET    | `/api/v1/repos/{owner}/{repo}/hooks/{id}/deliveries` | CanManage | List delivery history                                                                                                  |
| POST   | `/api/v1/repos/{owner}/{repo}/hooks/{id}/redeliver`  | CanManage | Redeliver the delivery named by `?delivery_id=`; 422 when its issue or pull request is private, 404 once it is deleted |

An organization's hooks are under `/api/v1/orgs/{org}/hooks` with the same verbs (list, create, `PATCH` events, delete,
`/{id}/deliveries`, `/{id}/redeliver`), owner only; a token needs `repo:admin`. Creating one needs the same confirmation
as a repository webhook.

HTMX requests for create/delete swap `fragment-webhooks-list` into `#webhooks-list`.

Default events when `events` is omitted: `push,issues,pull_request`. A `PATCH` accepts `push`, `issues`, `pull_request`,
`issue_comment`, `create`, `delete`, `repository`, `workflow_run`, `release` and `pull_request_review`
(`service.WebhookEvents`).

## WebhookService (`internal/service/webhook_service.go`)

- `Create(ctx, repoID, url, secret, events)` → `(*Webhook, error)`; a refused URL is a `*WebhookURLError` whose `Reason`
  is safe to show
- `ListByRepo(ctx, repoID)` → `([]Webhook, error)`
- `Delete(ctx, id, repoID)` → `error`
- `ListDeliveries(ctx, webhookID, repoID)` → `([]WebhookDelivery, error)`
- `CreateForOrg(ctx, orgID, url, secret, events)`, `ListByOrg`, `CountByOrg`, `DeleteForOrg(ctx, id, orgID)`,
  `ListDeliveriesForOrg`, `RedeliverForOrg`, `UpdateEventsForOrg` — the organization counterparts; the URL guard and
  `*WebhookURLError` are the same
- `Dispatch(repoID, event, payload)` — fire-and-forget; call as `go s.Webhook.Dispatch(...)`; also reaches the hooks of
  the repository's organization
- `PushPayload(repo, pusher, PushRef)` → `map[string]any`; `PushRefOf(gitRepo, cmd)` builds the `PushRef`
- `RefPayload`, `CommentPayload`, `SynchronizePayload`, `RepositoryPayload` → `map[string]any`
- `Ping(hook, key, scope)` — delivers `ping` to one hook; the create handlers call it
- `DispatchDeleted(repo, item)` — sends `deleted` for an issue or a pull request, after the deletion is committed
- `IssuePayload(action, repo, issue)` → `map[string]any`
- `PullPayload(action, repo, pr)` → `map[string]any`
- `WorkflowRunPayload(repo, run, runURL)` → `map[string]any`; sent by the callback `WorkflowRunService.WithCompleted`

## Repo Settings Page

`/{owner}/{repo}/settings` (write access required) — shows a **Collaborators** section, a **Webhooks** section, and (for
repo owners, and org owners on org repos) a **Transfer ownership** danger zone. The collaborators section is only
editable by the repo owner or an org owner (`CanManage`). Collaborators with `admin` role can see the settings page
(write access) but cannot modify collaborators or transfer.
