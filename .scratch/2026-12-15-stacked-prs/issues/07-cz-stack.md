# 07: cz stack create, submit, sync and view

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: 04

Spec: [../spec.md](../spec.md) (CLI)

## What to build

- `cz stack create <branch>`: `git switch -c` from the current branch; set `branch.<branch>.czParent` and
  `branch.<branch>.czParentSha`.
- `cz stack submit`: bottom-up, push each branch with `--force-with-lease`, open missing pull requests (base = parent
  branch, title from the first commit), then `POST …/stacks`.
- `cz stack sync`: fetch; refuse, naming them, if local branches have commits their remotes don't; read the Stack from
  the server and rewrite local config; delete local branches of merged pull requests; reset branches the server
  already restacked to their remotes; `git rebase --onto <new base> <czParentSha> <branch>` the rest bottom-up; on a
  conflict stop with "resolve, `git rebase --continue`, then `cz stack sync`"; push what was rebased.
- `cz stack view`: the chain with number, state, checks and reviews.
- Docs: a "Stacks" section and the scope table rows in `docs/cli.md`.

## Acceptance criteria

- [ ] create → submit opens a linked three-PR Stack (e2e against a real server with real git)
- [ ] After a squash merge of the Bottom and the server's cascade, sync drops the merged branch and resets the rest
      without duplicating commits (e2e)
- [ ] After a Parent gets new commits, sync rebases the Child onto it (e2e)
- [ ] sync refuses with unpushed local commits (e2e)
- [ ] sync stops on a conflict and resumes after `git rebase --continue` (e2e)
- [ ] view prints the chain and states (unit test on the formatter)
