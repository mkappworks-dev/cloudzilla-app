# 45. Git: shallow and partial clones

| Field      | Value                                   |
| ---------- | --------------------------------------- |
| Status     | `ready-for-agent`                       |
| Blocked by | —                                       |
| Release    | v0.16.0                                 |
| Effort     | L                                       |
| Branch     | `feat/shallow-clones`                   |
| Worktree   | `.worktrees/feat+shallow-clones`        |
| PR title   | `feat(git): shallow and partial clones` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Shallow clones and fetches, over HTTPS and SSH: `git clone --depth`, and fetching more history later.
- Partial clones with `--filter`, where Git asks for the missing objects when it needs them.

## Read first

- `docs/git-transport.md`
- `docs/private-branches.md` (fetching, strict commits)
- `docs/ci.md` (what a runner does)

## Watch for

- go-git's server refuses shallow requests with "shallow not supported", in its `plumbing/transport/server/server.go`.
  To decide: extend it here, or upstream.
- A client can name an object, or ask for a missing one later. Private branches must stay hidden then too. Give the same
  answer for a hidden object and a missing one.
- A push from a shallow or partial clone must still pass the connectivity check. The push rules and the secret scan must
  still judge every new commit.
- `cz-runner` fetches a commit with its whole history today. A shallow checkout would be faster. Some Jobs read history,
  for example with `git describe`, so they need a way to ask for it.
- Measure the server's time and memory on a large repository before and after.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-shallow-clones/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] In the same PR, this page deleted and its row in the [roadmap](../README.md) marked `done (#PR)`
