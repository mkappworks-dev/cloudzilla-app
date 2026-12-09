# Git LFS (ROADMAP 17.1)

Created: 2026-12-09
Category: enhancement
Status: ready-for-agent

Decisions confirmed by the maintainer on 2026-12-09 over two grill rounds. Supersedes the 17.1 sketch in
`docs/ROADMAP.md` where they differ.

## Problem Statement

A Repository with large files (datasets, media, build assets) can't use Git LFS on Cloudzilla. `git lfs push` finds no
LFS server over HTTP, and over SSH the Instance refuses `git-lfs-authenticate`, which the client treats as fatal. Users
either commit the large files into Git history or host the Repository elsewhere.

## Solution

Cloudzilla serves Git LFS for every Repository, over HTTP and for SSH remotes, with the permissions the Repository
already has. LFS objects live on the storage `Backend`, count against an optional LFS quota, follow forks and merged
pull requests, are fetched by imports and pull mirrors, and show as LFS files in the web UI.

## User Stories

1. As a writer, I want `git lfs push` to work against an HTTPS remote with my personal access token, so that large files
   stay out of Git history.
2. As a writer with an SSH remote, I want LFS to work with my SSH key alone, so that I need no second credential.
3. As a reader, I want `git clone` and `git lfs pull` to fetch the real files, so that my checkout is usable.
4. As an anonymous visitor, I want to download LFS objects of a public Repository, so that public clones work.
5. As an Owner of a private Repository, I want its LFS objects unreadable to anyone who can't read the Repository, even
   if they know an oid.
6. As a deploy key holder, I want LFS downloads, and uploads when the key is writable, so that automation works.
7. As a holder of a `repo:read` token, I want downloads to work and uploads to be refused with a clear message.
8. As a writer, I want objects the Repository already has to be skipped on push, so that pushes are fast.
9. As a writer, I want a corrupted or truncated upload refused, so that no bad object is ever served.
10. As a writer, I want an upload over the size limit or the quota refused with a message naming the limit.
11. As an operator, I want `quota.{user,org}.lfs_bytes`, so that one owner can't fill the storage.
12. As an operator, I want LFS objects on the same local or S3 `Backend` as other files, so that backup is unchanged.
13. As an operator, I want to turn LFS off with `lfs.enabled`.
14. As an operator, I want objects no Repository links to be deleted automatically.
15. As a forker, I want my fork's LFS files to download, so that the fork is complete.
16. As a template user, I want the new Repository to have the template's LFS files.
17. As a maintainer merging a fork's pull request, I want its LFS files to become the base Repository's, so that the
    default branch stays complete after the fork is gone.
18. As a maintainer, I want a stranger's open pull request to cost my quota nothing.
19. As a reader on the web, I want a file stored with LFS shown as such, with its size and a Download button.
20. As a writer on the web, I want editing of a pointer file refused, so that I can't corrupt it by hand.
21. As a reader following a raw link, I want the real file, not the pointer.
22. As an importer, I want LFS objects copied with the history, so that the new Repository is complete.
23. As a pull mirror owner, I want each sync to fetch new LFS objects.
24. As an importer, I want an LFS failure reported without losing the imported Git history.
25. As a user of a renamed or transferred Repository, I want LFS to keep working.

## Implementation Decisions

### Model and storage

- Two tables (migration 143): one row per stored object (oid, size, `unlinked_at`), and one link row per
  (Repository, oid), cascading with the Repository.
- One object per oid at key `lfs/<oid>`. A link grants access, never the object's existence
  ([ADR 0006](../../docs/adr/0006-lfs-access-comes-from-a-link.md)).
- Layering follows the repo's rule: an LFS store, an LFS service owning authorization-independent logic (batch, upload,
  linking, quota, tokens), a GC service, and a thin handler.

### Protocol

- `POST /{owner}/{repo}.git/info/lfs/objects/batch`, and `GET`/`PUT /{owner}/{repo}.git/lfs/objects/{oid}`.
  `basic` transfer, `sha256` only. No `verify` action: the `PUT` verifies.
- Batch accepts `application/vnd.git-lfs+json` with or without a charset; errors use the LFS error body.
- Upload batch: an object linked to this Repository gets no `actions`; any other gets an `upload` action, whether or not
  the Instance already holds the bytes. Download batch: linked objects get a `download` action, others a per-object
  `404`. A malformed oid or negative size is a per-object `422`, as is a size over `lfs.max_object_bytes`.
- Request codes: `401` with `LFS-Authenticate: Basic realm="Git LFS"`; `403` read but not write; `404` unknown or
  unreadable; `413` over 1000 objects; `507` over quota.
- Action URLs come from `server.base_url`. Each carries an `Authorization` header with a token bound to Repository,
  operation and principal, plus `expires_in` (1 h), HMAC-keyed from `auth.jwt_secret` with a purpose label. Permissions
  are checked again on every use.
- `PUT` spools to a temp file, checks size and sha256, then puts into the `Backend`. The `Content-Type` is ignored (the
  client sniffs it). Once the body is received the put and link finish even if the client disconnects: the client gives
  up after 30 s of silence, and its retry then finds the object present.
- `GET` streams the object with `Content-Length`; `Range` is not required (the client restarts).
- `/info/lfs/locks*` answers `404`, which the client reads as "no locking" and pushes normally.

### Auth

- HTTP: anonymous download on public Repositories; otherwise a personal access token as Basic password, or Bearer, as
  for Git over HTTP. Download needs `repo:read` and `CanRead`; upload needs `repo:write`, `CanWrite` and a writable
  Repository (not archived, not a pull mirror). Token repo and org targets are enforced.
- SSH: `git-lfs-authenticate <path> upload|download` (path with or without a leading slash) returns `href`, `header`
  and `expires_in`. User keys follow `CanRead`/`CanWrite`; deploy keys follow their Repository and `read_only`.
  `git-lfs-transfer` stays rejected, and the client falls back to HTTPS.
- The CI job token gets no LFS access.

### Middleware

- CSRF skips LFS `POST`/`PUT` only for header-authenticated or credential-less requests; the LFS handlers never accept
  a session cookie.
- Its own `lfs` rate-limit resource, keyed per user for tokens, like the `registry` resource.
- `PUT` is a streamed upload (no form or API body cap), and `PUT`/`GET` clear the server's 15 s deadlines.
- Renamed-Repository redirects apply to LFS paths as to Git paths.

### Quota

- `quota.user.lfs_bytes` and `quota.org.lfs_bytes`, default `0` (off), separate from `storage_bytes` and
  `package_bytes`. Usage is each distinct object linked to any live Repository of the owner, once. A superadmin's
  personal account is exempt. Reaching the quota exactly is allowed.
- Checked at upload batch and again at link time. Concurrent uploads may overshoot slightly (accepted, as for Git
  storage).
- A fork or template copy that would put the new owner over is refused. A transfer moves usage to the new owner without
  a check, as for Git storage.

### Linking without upload

- Fork and template creation copy the source's links.
- Merging a cross-repository pull request (any merge method) links, to the base, the pointers found in the merged
  commits whose oid is linked to the head Repository. Nothing is linked when the pull request is opened. A merge that
  would exceed the base owner's quota is refused. An oid the head Repository lacks does not block the merge.

### Garbage collection

- An hourly sweep stamps objects with no link, and after `lfs.gc_grace` (24 h) deletes the object then the row, under
  the same row locking as the registry sweep, so a racing upload either waits or stores the bytes again.
- Removing a file from history frees nothing; only removing the Repository (or its owner) does.

### Web

- A pointer whose oid is linked to the Repository shows an LFS card (size, oid, Download) on the file page, with no
  edit (no pointer file, linked or not, can be edited in the browser). Raw serves the object, with the same headers as today's raw and no 25 MiB cap. An unlinked pointer shows as
  plain text. Diffs and zip archives keep pointers. The card gets a mock first, and the standing mock is updated.

### Import and pull mirrors (second PR)

- After the Git clone or fetch, fetch the objects named by pointers in the new history from `<url>.git/info/lfs`, using
  the SSRF-guarded import client for the batch call and every returned `href`, never forwarding the upstream credential
  to another origin. Size and hash are verified and quota applies.
- A failure is recorded on the Import or mirror status and does not fail the Git side; a later mirror sync retries.

### Config

`lfs.enabled` (default `true`; `false` makes the endpoints `404` and `git-lfs-authenticate` fail with a message),
`lfs.max_object_bytes` (5 GiB, S3's single-put limit), `lfs.gc_grace` (24 h), and the two quota keys. Zero or negative
limits stop startup, as for the registry.

## Testing Decisions

- Test external behaviour: status codes, bodies and what a client can read, not rows.
- Seams, all existing: the router-level HTTP tests (batch, transfer, auth, quota, web), the SSH server test harness for
  `git-lfs-authenticate`, and service tests on the real test database for the sweep, fork and merge linking.
- Prior art: the registry's handler and GC tests, the SSH server tests.
- Acceptance: a real `git lfs` client against a throwaway server, over HTTPS and SSH: push, fresh clone, public and
  private, a refused reader push, fork, pull request merge, and (second PR) import and mirror.

## Out of Scope

- File locking, `git-lfs-transfer`, presigned or direct-to-S3 transfers, per-Repository toggle.
- Rejecting pushes whose pointers name missing objects (follow-up; GitHub and GitLab do reject).
- Pruning links no ref reaches (follow-up).
- LFS checkout in Workflows (follow-up).
- LFS objects in zip archives, rendered diffs, or secret scanning; custom upstream endpoints from `.lfsconfig`.

## Further Notes

- Because a fork is a separate Repository, pushing commits fetched from its upstream needs the objects locally
  (`git lfs fetch upstream --all`).
- Before merge, a base Repository's `refs/pull/N/head` can't download a fork's objects; fetch from the fork.
- Protocol sources (git-lfs at `70ab27b`):
  [batch](https://github.com/git-lfs/git-lfs/blob/70ab27b7190ed1ff46675cee08bcac90390f5072/docs/api/batch.md),
  [basic transfers](https://github.com/git-lfs/git-lfs/blob/70ab27b7190ed1ff46675cee08bcac90390f5072/docs/api/basic-transfers.md),
  [authentication](https://github.com/git-lfs/git-lfs/blob/70ab27b7190ed1ff46675cee08bcac90390f5072/docs/api/authentication.md),
  [server discovery](https://github.com/git-lfs/git-lfs/blob/70ab27b7190ed1ff46675cee08bcac90390f5072/docs/api/server-discovery.md),
  [locking](https://github.com/git-lfs/git-lfs/blob/70ab27b7190ed1ff46675cee08bcac90390f5072/docs/api/locking.md),
  [upload client](https://github.com/git-lfs/git-lfs/blob/70ab27b7190ed1ff46675cee08bcac90390f5072/tq/basic_upload.go).

## Comments

**Phase 20.1 agent (relayed by Claude), 2026-12-09:** `cz-admin migrate-storage` (branch
`feat/phase-20.1-storage-backend`, not merged) walks `storage.local.root`, so objects stored through `storage.Backend`
at `lfs/<oid>` are migrated with no registration or code change. Both branches may add text to `docs/storage.md`, and
20.1 takes ADR numbers 0006 and 0007: check numbering after merging main.
