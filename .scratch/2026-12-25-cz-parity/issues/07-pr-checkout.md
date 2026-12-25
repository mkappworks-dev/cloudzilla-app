# 07: cz pr checkout

Created: 2026-12-25
Category: enhancement
Status: done
Blocked by: 02

Spec: [../spec.md](../spec.md) (`cz pr checkout`; decisions 4, 5 and 6)

## What to build

- The command on top of `checkout` in `stack_git.go`.
- `czPrHead` in the branch's git config.

## Files

- `cmd/cz/pr_checkout.go`, `cmd/cz/stack_git.go`, `docs/cli.md`

## Acceptance criteria

- [x] Works for a head in the repository, in a fork, and from a clone of the fork
- [x] Every refusal leaves refs, index and working tree as they were
- [x] A branch with own commits never moves except by fast-forward
- [x] An unreadable and a deleted fork each get their own message
- [x] The token is in no argument, URL or config file
- [x] Checked with a fork whose branch holds LFS files, and the outcome documented
