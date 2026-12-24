# 05: cz-runner: output file, hashFiles and cache archives

Created: 2026-12-24
Category: enhancement
Status: done
Blocked by: 02

Spec: [../spec.md](../spec.md) (Job `outputs`, Dependency cache)

## What to build

- A parser for the `GITHUB_OUTPUT` file: `name=value` and `name<<DELIMITER`, the 1 MiB limit, no NUL.
- `hashFiles` over the checkout directory with the workflow package's globs; links are not followed.
- Cache paths: relative or `~/`, inside the workspace, no globs.
- Pack: copy the paths out of the container, keep only entries under them, gzip to a temp file. Unpack: `tar` inside the
  container as the Job's user. No `tar` in the image is a miss with a warning.
- Client calls for restore and save, and the version hash (paths and architecture).
- Everything in new files. Tickets 09 and 10 call them from the Job.

## Files

- `internal/ci/runner/outputs.go`, `hashfiles.go`, `cache.go` (new), `client.go`

## Acceptance criteria

- [x] Table tests for the output file, malformed input included
- [x] `hashFiles` is stable, ignores order on disk, and is empty with no match
- [x] A pack and unpack round trip keeps modes and links; entries outside the declared paths are dropped
- [x] A path that leaves the workspace is refused
- [x] Any cache error is returned as a warning, never as a Job failure

## Notes

- Tickets 09 and 10 call `parseOutputs`, `hashFiles`, `restoreCache` and `saveCache`. The last two return a line for the
  Job's log; `restoreCache` also says whether the Job should save the entry at its end.
- `**/go.sum` also matches the file at the root, unlike the filters of `on:`, where `**/` needs a directory.
- The server refuses a cache by its declared size before the body is sent.
- Checked with Docker 29 on `alpine:3` and `ubuntu:24.04` as the unprivileged user: files, modes and links come back.
  BusyBox's tar leaves a read-only directory writable.
