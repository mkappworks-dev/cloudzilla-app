# 17. Code: merge queue

| Field      | Value                         |
| ---------- | ----------------------------- |
| Status     | `ready-for-agent`             |
| Blocked by | [01](./01-ci-triggers.md)     |
| Release    | v0.15.0                       |
| Effort     | L                             |
| Branch     | `feat/merge-queue`            |
| Worktree   | `.worktrees/feat+merge-queue` |
| PR title   | `feat(pulls): merge queue`    |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- A per-branch merge queue: each queued pull request is tested on top of the ones ahead of it and merged in order when
  its checks pass.
- A failed entry leaves the queue and the ones behind it are re-tested.

## Read first

- `docs/pr-merge.md`
- `docs/stacked-prs.md`
- `docs/ci.md`

## Watch for

- Queue refs start CI through 01's trigger work; agree the event name there.
- Auto-merge and Stacks merging must not race the queue.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-merge-queue/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
