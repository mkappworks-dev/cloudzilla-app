# 03: Store and build the index

Created: 2026-12-28
Category: enhancement
Status: ready-for-agent
Blocked by: 02

Spec: [../spec.md](../spec.md) (The index)

## What to build

- Migration 217 (check the number again), model and store.
- A builder that reads the files of a commit whose content isn't stored, two at a time on the server and one per
  repository, with a bounded queue.
- Compare table layouts on a repository of about 50,000 files and keep the one that meets the spec.

## Acceptance criteria

- [ ] A second commit reads only changed files
- [ ] A lookup costs in proportion to the files that hold the name; numbers are recorded here
- [ ] Building doesn't run on push or page view
- [ ] A cancelled or failed build leaves a state the next lookup recovers from
- [ ] Shutdown stops builds
