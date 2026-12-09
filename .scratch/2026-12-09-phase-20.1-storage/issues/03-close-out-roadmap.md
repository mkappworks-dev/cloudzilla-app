# 03: Close out Phase 20.1 in the roadmap

Created: 2026-12-09
Category: enhancement
Status: ready-for-agent

**What to build:** the roadmap says what shipped and what was dropped. See [spec](../spec.md).

**Blocked by:** 01, and `tech/drop-graphql-phase` landing on `main`.

- [ ] `origin/main` is merged first
- [ ] Only §20.1 and its summary row change: S3-compatible storage only, GCS dropped (ADR 0007), git on disk (ADR 0006)
- [ ] ADR numbers are still unique after the merge
- [ ] The LFS spec under `.scratch/` has the migration note, if it exists by then
