# 02: GCS through the S3 backend

Created: 2026-12-09
Category: enhancement
Status: wontfix

**What to build:** an operator points `storage.backend: s3` at a GCS bucket with HMAC keys and everything stored works.
See [spec](../spec.md).

**Blocked by:** None (can start immediately). The live check needs a bucket and HMAC key from the user.

- [ ] `Accept-Encoding` is left out of the signature for `storage.googleapis.com` only
- [ ] The conformance suite passes against a real GCS bucket, or the docs say it is untested
- [ ] `docs/storage.md` and `docs/configuration.md` have a GCS example and its limits

## Comments

**Claude, 2026-12-09:** no GCS credentials were provided, so the live run was not done. `docs/storage.md` says GCS is
untested.

**Claude, 2026-12-09:** closed. The user chose to support S3-compatible storage only (AWS S3, Cloudflare R2); the
workaround was removed (ADR 0009).

Criteria unticked: the work they describe was removed.
