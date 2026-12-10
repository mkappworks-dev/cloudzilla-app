# 01: `cz-admin migrate-storage`

Created: 2026-12-09
Category: enhancement
Status: done

**What to build:** an operator with `storage.s3.*` filled in runs one command, and every local object is in the bucket and
verified. See [spec](../spec.md).

**Blocked by:** None (can start immediately).

- [x] Copies every object under `storage.local.root` regardless of `storage.backend`, honouring `storage.s3.prefix`
- [x] A rerun uploads only missing or differing objects
- [x] One failure doesn't stop the run; failed keys are listed and the exit code is non-zero
- [x] A missing bucket, bad credentials or a missing root fails before any copy
- [x] Temp files are skipped silently; other unusable files are reported
- [x] Local files are untouched
- [x] Verified against versitygw in Docker
- [x] `docs/storage.md` and `docs/deployment.md` give the procedure, including the stopped final pass
