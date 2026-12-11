# 38: Rebase merge, allowed merge methods, and delete branch after merge

Created: 2026-12-11
Category: enhancement
Status: needs-triage

Spec: [spec.md](../spec.md) (Stream 5: scale and forge depth)

Type: gap · Effort: S-M · Evidence: verified in code

## Evidence

- `docs/pr-merge.md:20-24`: fast-forward, merge commit, squash only; no per-repo allowed-methods setting
- No delete-head-branch control on the PR page and no auto-delete setting

## User impact

Linear-history teams must rebase by hand; merged branches pile up.

## What to build

- [ ] Delete-branch button after merge plus a repo setting to auto-delete (S)
- [ ] Rebase merge and per-repo allowed methods (M)
