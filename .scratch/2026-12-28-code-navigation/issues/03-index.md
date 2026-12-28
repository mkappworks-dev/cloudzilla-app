# 03: Store and build the index

Created: 2026-12-28
Category: enhancement
Status: done
Blocked by: 02

Spec: [../spec.md](../spec.md) (The index)

## What to build

- Migration 217 (check the number again), model and store.
- A builder that reads the files of a commit whose content isn't stored, two at a time on the server and one per
  repository, with a bounded queue.
- Compare table layouts on a repository of about 50,000 files and keep the one that meets the spec.

## Acceptance criteria

- [x] A second commit reads only changed files
- [x] A lookup costs in proportion to the files that hold the name; numbers are recorded here
- [x] Building doesn't run on push or page view
- [x] A cancelled or failed build leaves a state the next lookup recovers from
- [x] Shutdown stops builds

## Comments

Measured with the Linux kernel's first 50,000 C and header files on PostgreSQL 18 in Docker, on the development machine.

| Layout                                                 | Size on disk | Insert | `mutex_lock`, 4,733 files | A name in 4 files |
| ------------------------------------------------------ | ------------ | ------ | ------------------------- | ----------------- |
| One row per file, name hashes under GIN, places packed | 403 MB       | 13 s   | 4 to 17 ms                | under 1 ms        |
| One row per file and name, B-tree on the name          | 850 MB       | 18 s   | 4 to 23 ms                | under 1 ms        |

The first one is built. Its hashes include the repository, so a name that is common elsewhere on the server costs
nothing here. Reading and parsing everything took 37 s with four parsers; finding what is missing among 50,000 files
takes 44 ms.
