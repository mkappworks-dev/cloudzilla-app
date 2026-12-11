# 36: Organization-level CI secrets and runners

Created: 2026-12-11
Category: enhancement
Status: needs-triage

Spec: [spec.md](../spec.md) (Stream 5: scale and forge depth)

Type: gap · Effort: M · Evidence: verified in schema

## Evidence

- `139_create_ci_secrets.sql`: `repo_id NOT NULL`, `UNIQUE (repo_id, name)`
- `137_create_ci_runners.sql:3`: scope `instance` or `repository` only; CI spec, Out of scope: org-scoped secrets and runners

## User impact

An org with many repos pastes the same secret into each, and rotation is one edit per repo.

## What to build

- [ ] Org scope in both tables with repo > org precedence
- [ ] Org settings UI and `docs/ci.md`
- [ ] Fork-approval rules unchanged
