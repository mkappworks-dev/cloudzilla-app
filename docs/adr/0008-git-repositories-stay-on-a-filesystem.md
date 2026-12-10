# 8. Git repositories stay on a filesystem, not on the storage backend

Status: accepted, 2026-12-09

Repositories, wikis and gists stay under `git.repos_root`; only other files go through `storage.Backend`. go-git and
both git transports need random access into packfiles and atomic lockfile and rename updates for refs, while the
`Backend` offers whole-object reads and writes with no ranged read, listing or compare-and-swap. Emulating those would
cost many round trips per clone and need our own ref locking, where a mistake corrupts repositories. Operators who need
remote disks can mount a block or network volume at `git.repos_root`.
