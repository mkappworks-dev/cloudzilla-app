# Git LFS

Cloudzilla is a Git LFS server for every Repository. A standard `git lfs` client works over HTTPS and SSH remotes with
no extra configuration. The code is `LFSService` and `LFSGCService`, behind `internal/handler/lfs_handler.go` and
`internal/ssh/lfs.go`; why access is a link and not the oid is [ADR 0006](./adr/0006-lfs-access-comes-from-a-link.md).

## Endpoints

| Endpoint                                              | Does                                  |
| ----------------------------------------------------- | ------------------------------------- |
| `POST /{owner}/{repo}.git/info/lfs/objects/batch`     | Batch API, `basic` transfer, `sha256` |
| `GET` and `PUT /{owner}/{repo}.git/lfs/objects/{oid}` | Download and upload one object        |
| `ssh … git-lfs-authenticate <path> upload\|download`  | The HTTPS endpoint and a token for it |
| `/{owner}/{repo}.git/info/lfs/locks*`                 | `404`: locking is not implemented     |

`git-lfs-transfer`, the pure-SSH protocol, is refused, and the client falls back to HTTPS. An SSH remote therefore needs
`server.base_url` to be a URL the client can reach.

## Authentication and access

- Anyone can download from a public Repository.
- Otherwise HTTP takes what Git over HTTP takes: a personal access token as the Basic password, or a Bearer token.
  Download needs `repo:read` and read access; upload needs `repo:write`, write access and a Repository that is neither
  archived nor a pull mirror. A token limited to repositories or organizations is held to them.
- SSH user keys follow the user's access. A deploy key follows its own Repository and `read_only`.
- Batch actions and `git-lfs-authenticate` carry `Authorization: LFS <token>`, good for one hour, one Repository and one
  operation. Permissions are checked again on every use.
- The handlers drop cookies, so a browser session can't act on these routes, and they are outside CSRF.
- A [Workflow token](./access-control.md#workflow-token) works like a personal access token, held to `contents`. Its
  batch actions carry the token itself, since an LFS token would outlive the Job. The runner's `czj_` token has no LFS
  access.

## Storage and links

An object is stored once per Instance at `lfs/<oid>` on the storage [`Backend`](./storage.md). `lfs_objects` links it to
each Repository that may read it. An upload of bytes the Instance already holds is still received and hashed.

Links are also copied, without an upload:

- from the source Repository to a fork or a template copy, at creation. A copy of a Repository with
  [private branches](./private-branches.md) gets only the links that its own files point to;
- from a fork to the base Repository when a pull request is merged, for the pointers the merge brings in. Opening the
  pull request links nothing, so a stranger's pull request costs the base owner no quota. Until the merge,
  `refs/pull/N/head` in the base can't be checked out with its large files: fetch from the fork, as
  [`cz pr checkout`](./cli.md#checking-out-a-pull-request) does.

**Sync fork** and **Update branch** on a pull request from a fork copy no links. The new pointers of the parent or the
base then name files that the fork doesn't have.

## Import and pull mirrors

After the Git fetch, an import or a mirror sync downloads the LFS objects that branch and tag history points to from
`<source>.git/info/lfs`. It goes through the same guard as the Git fetch (`import.allow_local_networks`,
`mirror.allow_local_networks`) and checks every server-supplied URL. It sends the source's credential only to the
source's own origin. Size, hash and quota apply as for an upload.

A failure never undoes the Git side. An import shows it on its status page, which then doesn't redirect. An import that
also brings issues or pull requests lists it in its report, and a retry fetches what is missing. For such an import, the
heads of open pull requests count as history. A mirror records it as the sync error and retries on the next sync,
without backing off the Git schedule. Only HTTP(S) sources are supported, and a custom endpoint in `.lfsconfig` is not
read.

## Quota

`quota.user.lfs_bytes` and `quota.org.lfs_bytes` (default `0`, off) count each distinct object linked to any live
Repository of an owner, once, apart from `storage_bytes` and `package_bytes`. A superadmin's personal account is exempt.
Over the quota, a batch or upload is refused with `507`, and a fork, template copy or merge that would pass it is
refused too. A transfer moves usage to the new owner without a check. Concurrent uploads can overshoot slightly.

## Garbage collection

An hourly sweep deletes objects that no Repository has linked for `lfs.gc_grace` (24 hours). Removing a file from
history frees nothing until [a prune](#push-integrity); deleting the Repository, or its owner, does.

## Push integrity

A push is refused when a pointer file in its new commits names an object the Repository doesn't link. The refusal gives
the path and oid of the first one. A `git lfs` client uploads before it pushes refs, which links the object, so only a
push made without `git lfs push` is caught. Only blobs under 1024 bytes that parse as a pointer count, and only those a
new commit adds or changes. A ref delete is not checked. `lfs.enabled: false` or `lfs.verify_pointers_on_push: false`
turns the check off.

At most `lfs.push_check_max_blobs` small blobs (10000 by default) are read per push. Past that the check logs a warning
and lets the rest through, so a large first import isn't refused. `0` reads them all, for an instance that would rather
pay for the read than let a pointer through unchecked.

The check reads a folder that commits share once, and goes through at most 20 million folders per push. Past that it
refuses the push and asks for fewer commits at a time. Unlike the blob limit, pushing in parts always gets past it, so
nothing goes in unchecked.

`cz-admin lfs prune [--repo owner/name] [--dry-run]` unlinks the objects that a Repository linked more than
`lfs.gc_grace` ago and that no ref's history points to. That is how a deleted branch's files stop counting against
quota. The sweep then deletes objects nothing links. `lfs.prune_unreferenced: true` runs the same prune daily from the
sweep job. It walks the full history of every ref, so it is off by default, and a Repository whose history can't be read
is skipped. A push stamps each link it verifies (`last_referenced_at`). The grace runs from the later of that and the
link's creation, so a prune that races the push leaves the link alone.

A repository's largest file size ([repo-rules](./repo-rules.md#push-rules)) is judged on what git stores, so a pointer
passes it. The refusal of a large file points here.

## Web

A pointer whose object the Repository links shows as an LFS file with its size and a Download button. Its raw URL serves
the object; an image also shows on the page. Pointer files can't be edited in the browser. Diffs and zip archives hold
the pointers, and secret scanning sees only the pointers.

## Configuration

`lfs.enabled`, `lfs.max_object_bytes`, `lfs.gc_grace`, `lfs.verify_pointers_on_push`, `lfs.push_check_max_blobs`,
`lfs.prune_unreferenced`, the two quota keys and `rate_limit.lfs.*`: see [configuration](./configuration.md).

## Operating it

- **Reverse proxy.** Pass the LFS paths with no request body limit and no buffering, as for the
  [registry](./package-registry.md#operating-it).
- **Temp space.** An upload is spooled to the OS temp directory before it is stored, so it needs room for the uploads in
  flight.
- **S3.** One object is one `PutObject`, which S3 caps at 5 GiB. After a very large upload the client may give up while
  the server is still writing to S3 (it waits 30 s). The server finishes, and the client's retry finds the object.

## Not implemented

Uploads by [edits by maintainers](./pr-merge.md#edits-by-maintainers), file locking, `git-lfs-transfer`, presigned
transfers, a per-Repository switch, LFS checkout in Workflows, and custom upstream endpoints from `.lfsconfig`.
