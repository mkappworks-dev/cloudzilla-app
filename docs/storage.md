# Object storage

Files that live outside git and PostgreSQL go through `internal/storage`. Today that means avatars, markdown image
attachments, release assets, CI logs and artifacts, account exports, registry blobs, generic package files and
[Git LFS](./git-lfs.md) objects. Git repos, wikis and gists live on a filesystem under `git.repos_root`.

## Backends

| `storage.backend` | Where objects go                                                                                             |
| ----------------- | ------------------------------------------------------------------------------------------------------------ |
| `local` (default) | Files under `storage.local.root` (`./storage`; `/data/storage` in the Docker image)                          |
| `s3`              | An S3 bucket on AWS, or on any S3-compatible server such as Cloudflare R2, Backblaze B2, Garage or versitygw |

```go
type Backend interface {
    Put(ctx context.Context, key string, r io.Reader, size int64) error
    Get(ctx context.Context, key string) (io.ReadCloser, error)   // ErrNotFound when missing
    Delete(ctx context.Context, key string) error                 // nil when missing
    Exists(ctx context.Context, key string) (bool, error)
}
```

### Keys

- Keys are `[a-z0-9._-]` segments joined by `/`, with no empty, `.` or `..` segment. `storage.ValidKey` checks this, and
  both backends refuse anything else.
- The local backend opens its root through `os.Root`, so no key or symlink can reach outside it.
- Each local `Put` writes a temp file and renames it into place.

### The S3 backend

- It uses aws-sdk-go-v2.
- With both `access_key_id` and `secret_access_key` set, those keys are used. Otherwise the SDK's default chain applies:
  env vars, shared files, then an EC2/ECS/IRSA role.
- Request and response checksums are sent only when an operation requires them. Since early 2025 the SDK adds CRC32
  headers by default, and several S3-compatible servers reject them.
- `storage.s3.prefix` goes in front of every key, so one bucket can serve several instances.

Startup stops on a configuration error: an unknown backend, `s3` without a bucket, only one of the two keys, or an
invalid prefix. An unreachable bucket does not stop startup. Each request that needs storage fails and is logged
instead.

### Examples

AWS, with an instance role:

```yaml
storage:
  backend: s3
  s3:
    region: eu-west-1
    bucket: cloudzilla-prod
```

Cloudflare R2:

```yaml
storage:
  backend: s3
  s3:
    endpoint: https://<account id>.r2.cloudflarestorage.com
    region: auto
    bucket: cloudzilla
    access_key_id: <R2 token key id>
    secret_access_key: <R2 token secret>
```

A local S3 endpoint for development is `docker compose --profile s3 up versitygw`, which serves the bucket `cloudzilla`
on port 7070:

```
CZ_STORAGE_BACKEND=s3 CZ_STORAGE_S3_ENDPOINT=http://localhost:7070 CZ_STORAGE_S3_BUCKET=cloudzilla \
CZ_STORAGE_S3_PATH_STYLE=true CZ_STORAGE_S3_ACCESS_KEY_ID=cloudzilla-dev \
CZ_STORAGE_S3_SECRET_ACCESS_KEY=cloudzilla-dev-secret make dev
```

The storage tests also run against a real server when these are set:

```
TEST_S3_ENDPOINT=http://localhost:7070 TEST_S3_BUCKET=cloudzilla \
TEST_S3_ACCESS_KEY_ID=cloudzilla-dev TEST_S3_SECRET_ACCESS_KEY=cloudzilla-dev-secret go test ./internal/storage/ ./cmd/cz-admin
```

## Moving from local disk to S3

`cz-admin migrate-storage` copies every object under `storage.local.root` to the bucket and prefix in `storage.s3.*`.

1. Fill in `storage.s3.*` and leave `storage.backend` as `local`.
2. Optionally run `cz-admin migrate-storage` while the server is up, to do the bulk of the copy.
3. Stop the server and run it again. This pass picks up what was written since the first one. The command can't tell
   whether a server is running.
4. Set `storage.backend: s3` and start the server.

With Docker Compose, after putting the `CZ_STORAGE_S3_*` variables in the service's environment:

```bash
docker compose run --rm --no-deps --entrypoint /app/cz-admin cloudzilla migrate-storage
```

- Each object is read back from the bucket and compared by SHA-256. A rerun uploads only what is missing or differs, so
  it is also how you resume. It downloads everything already copied, which your provider may charge for.
- A failed object is printed and the run carries on, exiting non-zero at the end. A bucket it can't write to and read
  from, or a missing local root, fails before anything is copied.
- Local files are never deleted, so you can switch back until the server has written new objects to the bucket.
- An object deleted between the two passes stays in the bucket as an orphan, which is safe to delete.
- A single upload stops at 5 GiB, the default `registry.max_blob_bytes`.
- Temp files from interrupted writes are skipped. Anything else that isn't an object, such as a symlink to a file, is
  printed. A symlinked directory fails the run, because its objects aren't copied: replace it with a real directory.
- A new kind of object needs nothing here, as long as it is stored through the `Backend`.

Git repositories, wikis and gists are not objects and stay under `git.repos_root`
([ADR 0008](./adr/0008-git-repositories-stay-on-a-filesystem.md)).

## Object layout

```
avatars/user/<user id>/<sha256 of the stored bytes>.<png|jpg>
avatars/org/<org id>/<sha256 of the stored bytes>.<png|jpg>
attachments/repo/<repo id>/<token>.<png|jpg|gif|webp>
releases/repo/<repo id>/<release id>/<token>.bin
exports/<user id>/<export id>.zip
ci/logs/repo/<repo id>/job/<job id>/<seq>-<token>.log
ci/artifacts/repo/<repo id>/run/<run id>/<token>.zip
ci/cache/repo/<repo id>/<token>.tar.gz
ci/actions/<sha256 of host/org/repo>/<commit>.tar.gz
registry/<64 hex digits of the blob's sha256>
lfs/<64 hex digits of the object's sha256>
```

- `users.avatar_key` and `organizations.avatar_key` hold the full key, or `''` for none.
- Because the hash is part of the key, an object never changes once written, and `GET /avatars/<key>` can be cached for
  a year.
- The owner id in the path means no two rows share an object.
- Replacing or removing an avatar, or deleting its user or org, deletes the object after the database change commits.
- Uploads and removals for one user or org run under a Postgres advisory lock (`AvatarStore.WithOwnerLock`). The same
  image always gives the same key, so without the lock a removal could delete an object that a concurrent re-upload had
  just pointed the row at again.
- If that delete fails, the failure is logged and the object stays as an orphan. Any object that no `avatar_key` points
  to is an orphan and is safe to delete.

## Backup and restore

`cz-admin backup` includes the local storage root in its archive, next to the database; an S3 bucket is not copied (see
[Backup and restore](./deployment.md#backup-and-restore)). Back up the bucket and prefix with your provider's versioning
or replication.

| Restored      | Result                                                                                                                                                                                                                                         |
| ------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Both          | Everything works.                                                                                                                                                                                                                              |
| Database only | Avatars, attachments and release assets whose objects are missing return 404. Each `<img data-avatar>` sits over its initials, and a capture-phase `error` listener in the layout hides a failed image, so pages show initials in their place. |
| Objects only  | Objects no row points at are orphans: harmless, and safe to delete. For attachments, the `attachments` table holds the only link to the repo, so restore it with the database.                                                                 |

## Avatars

Uploads go to `POST /settings/avatar` and `POST /orgs/{org}/settings/avatar` (org owners only), as multipart field
`avatar`. The handler is in `internal/handler/avatar_handler.go`.

`avatar.Process` handles each upload:

- **Limits:** the file is capped at 2 MB. Its type comes from its bytes: PNG, JPEG, GIF or WebP; the filename and
  declared type are ignored.
- **Size check:** an image over 4096 px a side (so at most about 16.8 MP) is rejected from its header, before any pixel
  is decoded.
- **Output:** the image is centre-cropped and scaled to at most 460 × 460, then re-encoded. It becomes a PNG if any
  pixel is transparent, otherwise a JPEG, and all metadata is dropped.

`GET /avatars/*` serves objects through the app:

- The key must match `avatars/(user|org)/<id>/<64 hex>.(png|jpg)`, and the user or org must still point at it. That
  check is one primary-key read, so made-up keys never reach the backend; the route isn't rate-limited.
- `GET` and `HEAD` are both served.
- Response headers: `Cache-Control: public, max-age=31536000, immutable`, `ETag`, `nosniff` and
  `Content-Security-Policy: default-src 'none'; sandbox`.
- A missing object is a 404 with `no-store`.

`components.Avatar(name, …)` renders the image for a user or org name. It finds the key in a map that the page handler
puts on the request context with `withAvatars` (one batched query) or `withKnownAvatars`. With no key, it falls back to
initials. Git commit authors use `components.Initials`, because an author name can match an unrelated username.

## Markdown image attachments

Pasting or dropping an image into a markdown editor on a repo page, or picking one with its Attach images button,
uploads it to `POST /{owner}/{repo}/attachments` (multipart field `file`) and inserts
`![name](/attachments/<token>.<ext>)`. The editors are wired by a script in `layout.templ`;
`<body data-attachments-url>` turns it on and shows the button, and `attachmentsURL` leaves it off when signed out,
outside a repo, and on the wiki. Wiki pages live in git, where the sweep below can't see what they reference. The
handler is in `internal/handler/attachment_handler.go`, the service in `internal/service/attachment_service.go`.

- **Who may upload:** anyone signed in who can read the repo, which is also who may comment. An unreadable or unknown
  repo is a 404.
- **Limits:** one image of at most 10 MB, PNG, JPEG, GIF or WebP, typed from its bytes (`attachment.Validate`). Declared
  dimensions over 16384 px a side are rejected from the header. The file is stored as uploaded, so animated GIFs survive
  and so does metadata such as EXIF GPS. Anyone who can read the repo can download the original.
- **Token:** 128 random bits. The URL carries no repo name, so renaming or transferring a repo doesn't break links in
  old comments.
- **Rows:** `attachments` holds the token, repo, uploader and storage key. `repo_id` has no foreign key, so the sweep
  can still find the rows of a repo removed by any path.

`GET` and `HEAD /attachments/<token>.<ext>` look the token up, then run `RepoService.CanRead` for the viewer on every
request. A repo made private, or soft-deleted, stops serving at once, and restoring it serves its images again. An
unknown token, a wrong extension and an unreadable repo are the same 404, so a private repo's images can't be told from
missing ones. Responses carry `Cache-Control: private, no-cache` with an `ETag` (the 304 comes after the permission
check), `Vary: Authorization, Cookie`, `nosniff` and `Content-Security-Policy: default-src 'none'; sandbox`. Unlike
avatars they can't be cached `public` or served by a CDN. `attachments` is a reserved owner name.

## Generic package files

`PUT /api/v1/repos/{owner}/{repo}/packages/generic/{name}/{version}/{filename}` stores the request body as one object
(`packages/generic/repo/{repoID}/{random token}.bin`, never the user's names). The flow follows release assets: the body
spools to a temp file while its SHA-256 is computed, the object is put with its exact size, then the row is written; a
failed row removes the object. Unlike release assets the size cap (`packages.max_file_bytes`) and the package quota are
enforced as bytes arrive, and the package, version and file rows are created in one transaction, so a refused upload
leaves nothing. The route is a streamed upload (`middleware.IsStreamedUpload`) and the handler clears the server
deadlines. Deleting a file or version deletes its objects after the rows are gone; a failed object delete is logged and
leaves an orphan under `packages/generic/` that no `package_files.storage_key` names. Purging a repository or deleting a
user or organization reads the keys first, lets the cascade drop the rows, then deletes the objects after the commit; a
failed delete is logged and leaves an orphan, as for release assets. See [api-reference](./api-reference.md#packages).

## Release assets

A writer uploads a file to a release with `POST /api/v1/repos/{owner}/{repo}/releases/{id}/assets` (multipart field
`file`, one per request; see [Release assets](./api-reference.md#release-assets)). The handler is in
`internal/handler/release_asset_handler.go`, the service in `internal/service/release_asset_service.go`.

- **Limits:** `release.max_asset_bytes` (512 MiB) per file and `release.max_assets` (20) per release. There is no type
  restriction. The count is checked under a lock on the release row, so concurrent uploads can't pass it together.
- **Names:** the user's filename is cleaned to `[A-Za-z0-9._-]` and at most 100 characters, and is unique within a
  release. It never reaches the key, which ends in a 128-bit random token.
- **Streaming:** the multipart body is read as a stream, never parsed into a form, and the router lifts the global form
  cap and CSRF's form parse for this one route (`middleware.IsStreamedUpload`), so a session needs the `X-CSRF-Token`
  header. The handler also clears the server's read and write deadlines, which suit pages, not 512 MiB.
- **Spooling:** the file is copied to a temp file in the OS temp directory while its SHA-256 is computed, then put into
  the backend with its exact size, because S3 needs the length before the first byte. Free space in the temp directory
  must cover the largest upload in flight.
- **Order:** the object is written before the row, and removed again if the row fails.
- **Rows:** `release_assets` holds the name, size, SHA-256, key and uploader. `repo_id` repeats `releases.repo_id` so a
  repo purge can find the objects after the cascade has deleted the rows.
- **Download:** `GET /{owner}/{repo}/releases/download/{tag}/{name}` runs `RepoService.CanRead` on every request and
  hides a draft's assets from anyone without `CanWrite`. Every refusal is the same 404. Responses are
  `application/octet-stream` with `Content-Disposition: attachment`, `nosniff` and
  `Content-Security-Policy: default-src 'none'; sandbox`, and they are never cached publicly: nothing here may be served
  by a CDN.

Deleting an asset or a release deletes the objects after the database change commits; so does
`RepoService.PurgeExpired`. Deleting a user or an org drops its repos' rows but not their objects. If an object delete
fails, the failure is logged and the object stays as an orphan: any object under `releases/` that no
`release_assets.storage_key` names is safe to delete.

## CI logs and artifacts

Job output and `artifacts:` archives from built-in CI ([ci](./ci.md#logs-and-artifacts)). The handlers are in
`internal/handler/ci_runner_log_handler.go` (the runner side), `workflow_log_handler.go` and
`workflow_artifact_handler.go`, the service in `internal/service/workflow_log_service.go`.

- **Logs:** the `Backend` can't append, so a log is a series of chunk objects, one per POST of the runner, each with a
  `workflow_log_chunks` row holding its first line, line count and key. `workflow_jobs.log_bytes` and `log_lines` count
  what the chunks hold, so the 20 MiB cap (`ci.max_log_bytes`) is a column read and survives the chunks' expiry. A
  chunk's row insert and the counter update are one statement-guarded transaction: if another chunk of the Job committed
  first, the write is retried with fresh offsets (three tries).
- **Line times:** a log line has no time of its own. The viewer shows the `created_at` of the chunk that holds it (about
  a second of output), so a Job whose chunks have expired has none.
- **Artifacts:** the runner's zip is spooled to a temp file while its SHA-256 is computed, then put with its exact size.
  `workflow_artifacts` holds the name, size, SHA-256, key and expiry. The count limit is checked under a lock on the Run
  row. Names are cleaned like release asset names, so they never reach the key.
- **Order:** the object is written before the row, and deleted again if the row fails.
- **Rows:** `job_id` and `repo_id` have no foreign keys, so the rows outlive a cascade that removes a repo, user or org
  and the sweep can find the objects it left.
- **Download:** the rules of [release assets](#release-assets) apply: `RepoService.CanRead` on every request, the same
  `404` for every refusal, `Content-Disposition: attachment`, `nosniff`,
  `Content-Security-Policy: default-src 'none'; sandbox`, `Cache-Control: private, no-cache`. An artifact past its
  expiry is a `404` before the sweep has deleted it. A repo made private or soft-deleted stops serving at once.
- **Retention:** `WorkflowLogService.Run` (`workflow_log.retention` in `main.go`, running even with `ci.enabled` off)
  sweeps hourly. It deletes chunks older than `ci.log_retention` and artifacts past their expiry, in batches of 500,
  rows first and objects after the delete commits. Run rows, Jobs, Steps and commit statuses are kept; a Job whose
  chunks are gone reads as an empty log.
- **Cleanup:** `RepoService.PurgeExpired` deletes a purged repo's rows and objects. Deleting a user or an org cascades
  the repos away, and the same call then runs `SweepOrphans`, which deletes rows whose repo or Job no longer exists. The
  hourly sweep does that too, so a missed delete is only late.
- A failed object delete is logged and leaves an orphan: any object under `ci/logs/` or `ci/artifacts/` that no
  `workflow_log_chunks` or `workflow_artifacts` row names is safe to delete.

## CI dependency caches

The archives Jobs restore and save, kept by `internal/service/ci_cache_service.go` behind the runner's
`POST /api/runner/jobs/{id}/cache/restore` and `/cache`. Nothing serves one to a browser or the API.

- **Rows:** `ci_caches` holds the repo, scope, key, version, size, SHA-256, storage key and last use, unique on the
  first four. The version is a hash of the runner's architecture and the path list. `repo_id` has no foreign key, for
  the reason artifacts have none.
- **Scope:** the server works it out from the Run, never from the request. A push or dispatch saves to its own ref and
  reads that ref, then the default branch. A pull request saves to itself and reads itself, its base, then the default
  branch. A fork pull request's Run is refused both calls with `403`.
- **Restore:** the exact key wins in any of those scopes, else each restore key in turn as a prefix, scope by scope,
  newest first. A row whose object is gone is deleted and counts as a miss.
- **Save:** spooled and stored like an artifact, object before row. A saved cache never changes, so the first save of a
  key wins and a later one answers `200` with `saved: false`. Over `ci.max_cache_bytes` is a `413`.
- **Limits:** a save that passes `ci.max_cache_bytes_per_repo` deletes the least recently used caches in the transaction
  that inserts it, under a per-repo advisory lock. `0` turns caching off. Caches don't count toward `quota.*`.
- **Cleanup:** the sweep, repo purge and user or org deletion above cover caches too. The sweep deletes those not saved
  or restored for `ci.cache_retention`. An object under `ci/cache/` that no `ci_caches` row names is safe to delete.

## Outside actions

A copy of each outside repository that a Workflow names with `uses: https://…`, one per commit, shared by the whole
Instance. A `ci_action_sources` row names each object: written object before row, and deleted row before object. The
hourly CI sweep deletes those unused for `ci.action_retention`. A copy that is missing is fetched again when a Job needs
it, so everything under `ci/actions/` is safe to delete.

## Registry blobs

The registry as a whole is described in [package-registry](./package-registry.md); this section is the object layout.

Container image layers and configs live under `registry/`, one object per digest, shared by every package. The key is
the hex digest only, so it always passes the key check. Which package may read a blob is decided by `package_blobs` link
rows, never by the object existing: knowing a digest grants nothing.

- Uploads spool to a temp file under `os.TempDir()/cloudzilla-registry-spool`, then the object is put with its exact
  size (S3 needs it). `main.go` empties that directory at startup and drops every `package_upload_sessions` row, so a
  restart loses in-flight uploads: the client starts again. The spool needs room for the user's in-flight bytes
  (`registry.max_inflight_bytes_per_user`, 10 GiB by default).
- The sha256 is computed when the upload is committed, by reading the spool file once more, because chunks arrive in
  separate requests.
- `Backend` has no ranged read, so a blob `Range` request reads and discards the bytes before the range.
- A link is written under `FOR SHARE` on the `registry_blobs` row. If the row is missing the object is put first and the
  row inserted, so a sweep that deleted the row cannot leave a link without an object.
- An object whose `registry_blobs` row is gone is an orphan and safe to delete.
- Deleting a tag, manifest or whole package, purging a repository and deleting an account only remove rows: links go by
  cascade, objects are never deleted inline. `RegistryGCService.Sweep` runs hourly (`registry.sweep` in `main.go`, also
  when `registry.enabled` is false) in four steps over batches of 500: it drops expired pending packages and upload
  sessions with their spool files and links no manifest of the package names that are older than `registry.gc_grace`;
  stamps `unlinked_at` on blobs with no link; then, per blob stamped more than a grace ago, locks the row
  `FOR UPDATE SKIP LOCKED`, re-checks that no link exists, deletes the object and then the row in one transaction. A
  blob of an aborted push is therefore deleted after two graces. A failed object delete rolls that blob back and the
  next run retries it.
- Download counts (`package_manifests.pull_count`, `package_tags.pull_count`) are kept in memory, one per manifest `GET`
  by tag or digest (not `HEAD`, not blobs), flushed every minute and after the HTTP server stops at shutdown; a crash
  loses the unflushed batch.

## Git LFS objects

One object per oid at `lfs/<oid>`, shared by every Repository that links it ([git-lfs](./git-lfs.md#storage-and-links)).
Deleting a Repository, user or organization removes links only; the hourly sweep deletes objects left without one. An
object under `lfs/` whose `lfs_blobs` row is gone is an orphan and safe to delete.

## Account export

Settings → Danger zone → _Export your data_ (`POST /settings/export`) queues a zip of what the user wrote. The handler
is in `internal/handler/export_handler.go`, the service in `internal/service/export_service.go`, the rows in
`account_exports` (`requested` → `running` → `ready` or `failed`).

- **Contents:** JSON files `profile.json` (with additional email addresses), `ssh_keys.json` (public keys only),
  `issues.json`, `comments.json`, `pull_requests.json`, `pull_reviews.json`, `pull_line_comments.json`, `gists.json`
  (with their files), `stars.json`, `follows.json` (the users the user follows), `watches.json` and
  `imported_names.json` (the [imported names](./repo-import.md#outside-authors) the user has claimed). Each file's
  columns are listed in `internal/store/export_data_store.go`, so a new column on a source table never reaches an export
  until it is added there. Repository and wiki git data, tokens, passkeys, password hashes and TOTP secrets are never
  included; a test greps the zip for them. Issues, comments, pull requests and reviews in a repository in the trash are
  left out; stars and watches are listed only for repositories the user can still read. Pull requests that are private,
  with their comments and reviews, are left out unless the user can still see them. What the user has read is left out,
  because it isn't something they wrote: `pull_file_views`, `pull_visits` and `pull_conversation_reads`.
- **Limits:** one export in flight per user (a partial unique index) and one request a day. A failed export doesn't
  count, so the user can ask again at once. A new request deletes the user's earlier exports.
- **Worker:** `ExportService.Run` (`account_export.run` in `main.go`) claims queued rows with `FOR UPDATE SKIP LOCKED`,
  one at a time per instance. `started_at` is the lease: a `running` row older than an hour is claimed again, which
  covers a worker that died. A shutdown mid-build leaves the row for that.
- **Streaming:** each file is written into the zip as its query's rows arrive, so memory doesn't grow with the data. The
  zip is spooled to a temp file in the OS temp directory, then put into the backend with its exact size, because S3
  needs the length before the first byte. Free space there must cover the largest export.
- **Order:** the object is written before the row turns `ready`. If the row is gone by then (the account was deleted
  during the build), the object is deleted again.
- **Download:** `POST /settings/export/{id}/download` re-authenticates the user like any sensitive action
  ([Confirming sensitive actions](./access-control.md#confirming-sensitive-actions)), then streams the zip with
  `Content-Disposition: attachment` and `Cache-Control: no-store`. Another user's export, one that isn't ready and one
  past its expiry are the same refusal. It is a POST so the password travels in the body, not a URL.
- **Email:** with SMTP on, the user is mailed when an export is ready; the message carries a link to the settings page,
  never to the file.
- **Cleanup:** every export, ready or failed, expires `ExportRetention` (7 days) after it finishes. The same loop
  deletes expired objects and rows. `UserService.DeleteUser` collects the user's export keys before the rows cascade
  away and deletes the objects after the transaction commits. A failed object delete is logged and leaves an orphan; any
  object under `exports/` that no `account_exports` row names is safe to delete.

### Cleanup

- **Repo purge:** `RepoService.PurgeExpired` deletes a purged repo's objects and rows. A soft delete keeps them, so
  Restore loses nothing.
- **Sweep:** `AttachmentService.Run` runs hourly (`attachment.sweep` in `main.go`). It deletes attachments whose repo no
  longer exists, which also covers org and user deletion, and uploads older than 24 hours (`AttachmentGrace`) that no
  stored markdown contains. It looks in issue, PR and discussion bodies, comments, reviews, line comments, replies,
  releases, milestones, saved replies and project card descriptions. Removing an image from a comment, or deleting the
  comment, frees it at the next sweep after the grace period.
- **Cost accepted:** the reference check is a substring scan of those tables for each candidate, once an hour. A draft
  left unsaved for over 24 hours loses its uploads.
- A failed object delete leaves the row, so the next sweep retries it.
