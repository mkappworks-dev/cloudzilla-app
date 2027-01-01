# Repository mirrors

A **pull mirror** is a read-only repository that keeps its branches and tags equal to an upstream's. An example is a
copy of `https://github.com/go-git/go-git` that builds and browsing can use, and that stays when the upstream goes away.
A [**push mirror**](#push-mirrors) goes the other way: an ordinary repository copies its branches and tags to another
server.

## Creating one

A mirror starts life as an [import](./repo-import.md) with **Keep this repository in sync** ticked, or `"mirror": true`
on `POST /api/v1/imports`.

- The interval is picked from presets (10 minutes, 1 hour, 8 hours, 1 day, 1 week) that fit `mirror.min_interval`, plus
  `mirror.default_interval`. The API takes any Go duration from `mirror.min_interval` to 30 days.
- The token is sealed with `security.secret_key` (see [Credentials](#credentials)); the username is stored as is. A
  token with no key configured is refused before the import starts.
- `RepoService.createFromImport` writes the `repo_mirrors` row right after the repo row. If that fails, the import is
  abandoned, so there is never a mirror without its row.
- The new mirror is indexed for code search and its dependencies parsed once. Plain imports skip this.
- The import is audited as `repo.mirror.create`.

An existing repository can't become a mirror. A mirror can't bring issues, pull requests, a wiki or releases, because it
is read-only and refuses pull requests.

## Syncing

`MirrorService.Sync` (`internal/service/mirror_service.go`) fetches into the live bare repo:

- **Refs:** `+refs/heads/*:refs/heads/*` and `+refs/tags/*:refs/tags/*`, forced, with `Prune`. The mirror follows force
  pushes and deleted branches and tags. An upstream's `refs/pull/*` is never fetched.
- **Guard:** the fetch goes through the import's SSRF guard (`importGuard`): private-network addresses are refused
  unless `mirror.allow_local_networks` is set. The pack, its objects and the ref advertisement are capped as for
  imports. A pack that takes more than the owner's [storage quota](./configuration.md#quotas) leaves fails the sync.
- **Packs:** go-git's client strips `thin-pack` from what it asks for, so fetched packs are self-contained and normally
  stay packed. See [git-transport: Thin packs](./git-transport.md#thin-packs).
- **No branches:** an upstream that advertises no branches fails the sync before the fetch, so prune can't delete the
  mirror's branches. The mirror keeps its last copy.
- **Default branch:** when the upstream's HEAD points elsewhere, the mirror's HEAD and `default_branch` follow. An
  upstream that doesn't say is handled as an import handles it.
- **Side effects:** the refs that moved are diffed into push commands, and the sync runs what a push would: push
  webhooks for updated branches (with an empty pusher name), `OnPostReceive` (contributor stats, open PRs' head SHAs),
  code search re-indexing and dependency parsing. These run on their own five-minute context once refs have moved, even
  if the sync's time is nearly up or following HEAD fails. The reason is that the next sync's diff won't see those refs
  again. A sync records no activity events, sends no notifications and closes no issues from commit messages: an
  upstream's `fixes #12` names the upstream's issue.
- **Failures:** returned as `MirrorSyncError`, with a message for the repo's admins that never carries the token: a
  private address, a size cap, the owner's storage quota, the timeout, rejected credentials, an empty upstream, or a
  generic "check that the source is reachable". The full error is logged.

After a sync that moved a ref, or after one that recorded an error, the mirror also fetches the
[LFS objects](./git-lfs.md#import-and-pull-mirrors) it is missing.

## Scheduling

`MirrorService.Run`, started from `cmd/server/main.go` when `mirror.enabled` is set:

- **Claiming:** every 30 s, or when woken, it claims due mirrors with `MirrorStore.ClaimDue`, an
  `UPDATE … WHERE repo_id IN (SELECT … FOR UPDATE SKIP LOCKED)`. Each claim sets a lease of `mirror.timeout` plus a
  minute. Two instances never claim the same mirror, and a crashed instance's lease expires.
- **Concurrency:** at most `mirror.max_concurrent` syncs run at once on each instance. When a sync finishes it wakes the
  loop, so a mirror waiting for a slot starts at once.
- **Shutdown:** `MirrorService.Shutdown` cancels the syncs in flight and releases their leases without recording a
  failure, so a restart or another instance syncs them at once. Refs a cancelled fetch already moved keep their new
  values but miss their side effects.
- **Success:** sets `next_sync_at` to now plus the interval.
- **Failure:** stores the message and backs off. The first failure after a success (failure count 1) sends the repo's
  managers a `mirror_failed` [notification](./notifications.md); further failures don't. The first failure waits one
  interval, and each further one doubles it, up to 24 h but never below the interval.
- **Schedules:** a sync that moves the default branch, or changes which one it is, rebuilds the repo's CI
  [schedules](./ci.md#schedule). They start no Runs while the repo is a mirror, so an upstream can't run code with the
  repo's secrets. The rows are ready for when mirroring stops. Syncs start no `push` Runs either.
- **Skipped:** archived and soft-deleted repos.
- **Requests during a sync:** Sync now and new settings set `requested_at`. A sync claimed before that leaves the mirror
  due when it finishes, rather than pushing the next sync out by the interval or backoff.
- **Sync now:** (`POST /api/v1/repos/{owner}/{repo}/mirror/sync`, `CanWrite`) makes the mirror due and wakes the loop. A
  sync already holding the lease finishes first. It is refused (409), and hidden, while `mirror.enabled` is off or the
  mirror is archived, since no sync would run.

Every schedule time the store sets comes from the database clock.

## Rename

A mirror can be [renamed or transferred](./repo-rename.md): the upstream URL is not ours and `repo_mirrors.repo_id`
doesn't change. The rename is refused with `409` (`ErrRepoSyncing`) while a sync holds the lease. The check is a
point-in-time read. A sync that claims the lease just after it therefore fails on its stale directory and backs off like
any failure. Archived mirrors can be renamed too.

## Read-only

`Repository.IsMirror` is derived with `EXISTS` on `repo_mirrors` in every repo query, and `Repository.ContentReadOnly()`
is true for mirrors and archived repos alike. `service.CheckContentWritable` refuses with `ErrRepoMirror` on every
git-content write:

- HTTP and SSH pushes, which get `Repository is a mirror and is read-only.`
- branch and tag create and delete
- merge and auto-merge
- applying suggestions
- web file edits
- release-created tags
- changing the default branch

The UI hides the matching controls. Creating a pull request into a mirror is refused with
`Pull mirrors are read-only; open the pull request upstream.`

Issues, discussions, the wiki and forks keep working. A fork of a mirror is an ordinary repository.

The code page opens with a strip naming the source, the last sync and **Sync now**. While syncs fail it turns red, with
the error, the next try and a link to the mirror settings.

## Managing

The settings page's **Mirror** section (`CanManage`) shows the sync status and edits the source URL, username, token and
interval.

- **Token:** write-only. An empty field keeps the stored token, and **Remove the stored token** clears it.
- **Rescheduling:** a new source or new credentials make the mirror due at once. A new interval counts from the last
  sync.
- **Stop mirroring:** deletes the row and its token. The repository keeps its branches and becomes writable. It can't be
  turned back into a mirror. It is refused (409) while a sync holds the lease, because that sync would go on
  force-fetching into the now writable repo.
- **Audit:** changes are audited as `repo.mirror.update` (the fields that changed and the URL, never the token) and
  `repo.mirror.delete`. Background syncs aren't audited.
- **Instance list:** `/admin/mirrors` (superadmins) lists every mirror with its status, last and next sync and last
  error, the longest failure streak first. Each is linked to that repository's Mirror section. It never shows
  credentials.

## Credentials

Tokens are sealed by `internal/secretbox`:

- AES-256-GCM, under a key derived with HKDF-SHA256 from `security.secret_key`, with the info string
  `cloudzilla/mirror-credential`.
- A version byte prefixes each value, and the purpose is bound as additional data.
- A stored token is never returned by the UI or API, and never logged.

Losing or changing the key makes stored tokens unreadable. Syncs then fail with "re-enter the token in the mirror
settings".

## Push mirrors

`PushMirrorService` (`internal/service/push_mirror_service.go`) copies a repository's branches and tags to a remote. Any
repository can have up to 10, each in a `push_mirrors` row (a repository's pull mirror stays in `repo_mirrors`).

- **Settings:** the **Push mirrors** card of repository settings (`CanManage`) adds, edits, syncs and removes them. A
  mirror has a URL, username, token (write-only, as for a pull mirror), interval, **Sync when this repository changes**
  and **Keep diverged refs**. Each row shows the last sync, its status and the next try. The JSON endpoints are in the
  [API reference](./api-reference.md#push-mirrors). They take a signed-in browser session only, never a token, so push
  mirrors are managed from the browser.
- **URL and credentials:** `http(s)` only, the same rule as an import. The host is checked twice. At save time, one that
  resolves to a private address is refused with a pointer to `mirror.allow_local_networks`. On every dial, the import
  guard that pull mirrors use checks it again. The token is sealed like a pull mirror's and sent as HTTP basic auth with
  the username. A mirror with a token needs an `https://` URL, because the token can write to the remote. Only
  `mirror.allow_local_networks` lifts that, for lab setups without TLS.
- **Scheduling:** the loop, lease, concurrency limit, backoff and shutdown behave as in [Scheduling](#scheduling), with
  their own `mirror.max_concurrent` slots, and a failure sends no notification. A sync that fails records the message
  and backs off; archived repositories still sync, so the remote ends up holding their final state.
- **Triggers:** these make a mirror with **Sync when this repository changes** due. None of them pushes inline:
  - an HTTP or SSH receive-pack and a web commit (`PushService.AfterPush`, which also covers `AfterWebCommit`: Update
    branch, applied suggestions and fork sync)
  - a merged pull request
  - a pull-mirror sync that moved refs
  - creating or deleting a branch or tag in the UI or API, or making a private branch visible (through
    `dispatchRefEvent`)
  - deleting or restoring a merged pull request's head branch (also through `dispatchRefEvent`)
  - a release that creates its tag

  A default-branch change does not, since HEAD isn't copied. A change made while a sync runs leaves the mirror due when
  it finishes.

- **What is copied:** branches and tags, not `refs/pull/*`, notes, LFS objects, the wiki or HEAD. A repository with no
  branches or tags syncs nothing, so it can't empty the remote.
- **Private branches** are never pushed. A copy the remote already has of a branch that became private later stays
  there, overwrite or not. Deleting it would tell the remote about the branch. The dialog that makes a branch private
  says that the copy stays. A push to a private branch, or its deletion, doesn't make the mirror due.
- **Overwrite (default):** the remote ends up equal to the repository. Each changed branch or tag is force-pushed. A
  branch or tag the remote has and the repository lacks is deleted, like `git push --mirror` limited to branches and
  tags. The refs are listed and spelled out one by one rather than pushed as `+refs/heads/*` with go-git's `Prune`. That
  would reverse the forced refspec into a destination that starts with `+`, and delete every remote ref it just pushed.
- **Keep diverged refs:** for a remote where someone else also pushes. New refs are pushed and a branch the remote tip
  of which is an ancestor of ours is fast-forwarded. A ref the remote has differently is left alone and counted as
  diverged. That is a branch whose remote tip isn't an ancestor of ours (or isn't in our object store, so it can't be
  proven), and any tag that points elsewhere. Refs only the remote has are never deleted. The sync records
  `N refs diverged: a, b` (five names at most) in `last_error` and counts as a success: the failure count stays 0 and
  the interval applies.
- **Packs:** go-git builds the whole outgoing pack in memory, with no size cap, so a very large repository needs memory
  on the instance to push. Remote refusals (a protected branch, a size limit) show the remote's own message, cut to 200
  characters.
- **Audit:** `repo.push_mirror.create`, `repo.push_mirror.update` (the changed fields and URL, never the token) and
  `repo.push_mirror.delete`.

## Configuration

| Key                           | Default | Meaning                                                                           |
| ----------------------------- | ------- | --------------------------------------------------------------------------------- |
| `mirror.enabled`              | `true`  | Run the sync loops and offer mirroring. When off, existing mirrors stay read-only |
| `mirror.allow_local_networks` | `false` | Let mirrors reach private-network sources                                         |
| `mirror.min_interval`         | `10m`   | Shortest sync interval                                                            |
| `mirror.default_interval`     | `8h`    | Interval for new mirrors                                                          |
| `mirror.max_concurrent`       | `3`     | Syncs at once on each instance                                                    |
| `mirror.timeout`              | `30m`   | Time limit for one sync                                                           |
| `security.secret_key`         | `""`    | Seals stored tokens; at least 32 bytes                                            |

See [configuration](./configuration.md) for the env vars.
