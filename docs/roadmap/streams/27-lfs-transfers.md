# 27. LFS: locking and transfers

| Field      | Value                                                         |
| ---------- | ------------------------------------------------------------- |
| Status     | `ready-for-agent`                                             |
| Blocked by | —                                                             |
| Release    | v0.18.0                                                       |
| Effort     | M–L                                                           |
| Branch     | `feat/lfs-transfers`                                          |
| Worktree   | `.worktrees/feat+lfs-transfers`                               |
| PR title   | `feat(lfs): file locking, ssh transfer and presigned uploads` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- The LFS locks API, enforced on push.
- `git-lfs-transfer` over SSH.
- Presigned uploads and downloads for S3 storage.

## Read first

- `docs/git-lfs.md`
- `docs/storage.md`
- `docs/git-transport.md`

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-lfs-transfers/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
