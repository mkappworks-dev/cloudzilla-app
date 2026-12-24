# 15. Rendering: image diffs

| Field      | Value                                                         |
| ---------- | ------------------------------------------------------------- |
| Status     | `ready-for-agent`                                             |
| Blocked by | —                                                             |
| Release    | v0.18.0                                                       |
| Effort     | M                                                             |
| Branch     | `feat/image-diffs`                                            |
| Worktree   | `.worktrees/feat+image-diffs`                                 |
| PR title   | `feat(diffs): side-by-side, swipe and onion-skin image diffs` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Changed images in commit, compare and pull request diffs shown side by side, swipe and onion-skin, with dimensions and
  size.

## Read first

- `docs/code-browser.md`
- `docs/git-lfs.md` (LFS images)

## Watch for

- Images stored in LFS must be fetched from LFS storage, not shown as pointer files.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-image-diffs/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
