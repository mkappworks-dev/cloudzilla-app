# 40: Reject pushes whose LFS pointers name missing objects

Created: 2026-12-11
Category: enhancement
Status: needs-triage

Spec: [spec.md](../spec.md) (Stream 5: scale and forge depth)

Type: gap · Effort: M · Evidence: verified in docs

## Evidence

- `docs/git-lfs.md:86-89`, Not implemented: "rejecting pushes whose pointers name missing objects"; `:62`: "Removing a file from history frees nothing"

## User impact

A broken push leaves pointer files that clone with no content, and owners at quota can't reclaim space.

## What to build

- [ ] Receive-pack checks pointers in pushed commits against stored objects
- [ ] A follow-up prune of unreferenced objects (may split out)
