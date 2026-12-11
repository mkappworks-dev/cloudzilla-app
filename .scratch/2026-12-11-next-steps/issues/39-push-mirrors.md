# 39: Push mirrors

Created: 2026-12-11
Category: enhancement
Status: needs-triage

Spec: [spec.md](../spec.md) (Stream 5: scale and forge depth)

Type: gap · Effort: L · Evidence: verified

## Evidence

- `docs/repo-mirrors.md:5`: "push mirrors are not built yet"; the mirrors spec sketches them under "Later: push mirrors"

## User impact

Teams that keep a GitHub copy or an off-site backup have to script it.

## What to build

- [ ] Reuse the pull-mirror scheduler, lease and encrypted credentials
- [ ] Settle the spec's open question on divergent refs first
