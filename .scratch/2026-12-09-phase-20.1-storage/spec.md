# Finish Phase 20.1: GCS support and `cz-admin migrate-storage`

Created: 2026-12-09
Category: enhancement
Status: ready-for-agent

## Problem Statement

An operator who started on local disk can't move to object storage without copying files by hand, with no way to know the
copy is complete or correct. An operator on Google Cloud can point `storage.backend: s3` at GCS, but requests are
expected to fail signature checks.

## Solution

`cz-admin migrate-storage` copies every object under `storage.local.root` to the bucket in `storage.s3.*`, verifies each
one and can be rerun until it succeeds. GCS works through the existing S3 backend with HMAC keys
([ADR 0007](../../docs/adr/0007-gcs-through-the-s3-backend.md)). Git repositories stay on disk
([ADR 0006](../../docs/adr/0006-git-repositories-stay-on-a-filesystem.md)).

## User Stories

1. As an operator, I want one command to copy all my local objects to S3, so that I can switch backends without losing
   avatars, attachments, release assets, CI output, exports, packages or registry blobs.
2. As an operator, I want to fill in `storage.s3.*` while `storage.backend` is still `local`, so that I can copy before
   switching.
3. As an operator, I want to copy while the server runs and run once more after stopping it, so that downtime is short.
4. As an operator, I want an interrupted run to resume when I rerun it, so that a network failure costs little.
5. As an operator, I want every object verified by content, so that a truncated or corrupted copy is replaced.
6. As an operator, I want one failed object not to stop the run, and a non-zero exit with the failed keys, so that
   scripts notice.
7. As an operator, I want a wrong bucket, bad credentials or a missing local root to fail at once, so that I don't read
   "0 copied" as success.
8. As an operator, I want my local files left alone, so that I can switch back.
9. As an operator, I want a summary of copied, already present, skipped and failed objects and bytes.
10. As an operator, I want the docs to give the whole procedure, including that the final pass needs a stopped server.
11. As an operator on Google Cloud, I want to use a GCS bucket with HMAC keys, so that I need no AWS account.
12. As an operator on Google Cloud, I want the docs to name what this path lacks: service-account and Workload Identity
    auth, organisation policies that block HMAC keys, and soft delete billing deleted objects for 7 days by default.
13. As a developer adding a stored kind (such as LFS), I want migration to cover it with no registration, so that nothing
    is silently left behind.

## Implementation Decisions

- **Source of truth:** the files under the local root. Keys are their relative paths. No database access and no consumer
  registry.
- **Skipped files:** the local backend's `.tmp-*` files (which are valid keys, so skipped by name), and anything that is
  not a regular file or not a valid key. Skips other than temp files are reported.
- **Verification:** read the destination object and compare its SHA-256 with the local file's. Equal: nothing to do.
  Missing or different: upload, read back, compare. No state file and no change to the `Backend` interface.
- **Preflight:** write, read and delete a probe object before copying. `Exists` can't do this, because a missing bucket
  also answers 404 and reads as "object absent".
- **Missing local root:** an error. The local backend creates its root on open, so check first.
- **Flags:** none beyond the global `--config`. One object at a time, no dry run.
- **Direction:** local to S3 only. `storage.backend` is ignored. Local files are never deleted.
- **Between passes:** an object deleted locally after being copied stays in the bucket as an orphan, which
  `docs/storage.md` already calls safe to delete.
- **Size:** a single PUT stops at 5 GiB, the default `registry.max_blob_bytes`. A larger object is reported as failed;
  the server can't upload one either.
- **GCS signing:** GCS rewrites the signed `Accept-Encoding` header and answers `SignatureDoesNotMatch`
  ([aws-sdk-go-v2#1816](https://github.com/aws/aws-sdk-go-v2/issues/1816)). When the endpoint host is
  `storage.googleapis.com`, take the header out before signing and put it back afterwards, with two `Finalize`
  middlewares around `Signing`, as
  [rclone does](https://github.com/rclone/rclone/blob/master/backend/s3/s3.go). Other endpoints are unchanged. This is a
  community report, not a vendor statement: only a live run confirms it.
- **GCS settings already right:** `WhenRequired` checksums mean no aws-chunked body, and GCS accepts
  `UNSIGNED-PAYLOAD`, any region name and path-style URLs
  ([headers](https://docs.cloud.google.com/storage/docs/xml-api/reference-headers),
  [signatures](https://docs.cloud.google.com/storage/docs/authentication/signatures)). Deleting a missing key returns
  404, which `Delete` already treats as success.
- **If the live run fails:** rclone also strips the SDK's `x-id` query parameter for GCS; whether these four operations
  need that is unknown.
- **No config change:** no `gcs` backend value and no `storage.gcs.*` keys.

## Testing Decisions

Test behaviour at two seams:

- **The `cz-admin` command**, run as the backup tests run theirs, against the fake S3 server and against versitygw in
  Docker: first run copies, second run copies nothing, a corrupted destination object is replaced, a failing object gives
  a non-zero exit while the others are copied, a missing bucket and a missing root fail, temp files are skipped, the
  prefix is honoured.
- **The S3 backend over a fake transport** for GCS: requests to the GCS host don't sign `Accept-Encoding` but still send
  it, and requests to other hosts are unchanged. versitygw accepts the signed header, so it can't show the bug.
- **Live GCS:** the existing real-server conformance test, run once with the operator's bucket and HMAC key.

## Out of Scope

- A native GCS client.
- Git repositories, wikis and gists on the backend.
- S3-to-local or bucket-to-bucket migration, deleting local files, concurrency, multipart upload.
- LFS storage (Phase 17.1).
- Reporting database rows whose object is already missing.

## Further Notes

- The roadmap edit waits for `tech/drop-graphql-phase` to land on `main`, and touches only §20.1 and its summary row.
- When the Phase 17.1 spec appears under `.scratch/`, add a note there: LFS objects that go through `storage.Backend` are
  migrated automatically.
