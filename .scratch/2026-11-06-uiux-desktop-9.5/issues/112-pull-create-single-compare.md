# Creating a pull request runs the diff twice, and a failed branch listing skips the branch check

Created: 2026-12-15
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-9-pull-create` | `.worktrees/fix+wave-9-pull-create` | — | polish (wave 9 review follow-ups) | S | — |

## Problem

1. `PageNewPullSubmit` (`internal/handler/pull_new_page_handler.go:284`) calls `comparePreview` to read `Missing`.
   `comparePreview` checks the branches, then runs the full `Code.Compare` (line 142). `CreateFromHead` then compares
   again, so every successful submit computes the diff twice.
2. When `ListRefs` fails or returns no branches, `comparePreview` returns early with `Missing` empty, so the guard is
   skipped. `CreateFromHead` still rejects a bad branch, so this fails open only as far as the service allows.
3. When a fork's branch listing fails, `hc.branches` is empty, so the page reports "no branch X in fork" and the
   submit says "Pick a base and head branch that exist." That is wrong about the cause.

## Scope

- Split the branch-existence check out of `comparePreview` (for example `missingBranch(…) (name, repo string, err
  error)`). The submit path calls only that check. The preview path calls it and then Compare.
- A listing error is an error: log it, and render "Couldn't list branches, try again" rather than a missing-branch
  claim.

## Acceptance criteria

- [x] A submit runs Compare at most once, through `CreateFromHead`
- [x] A handler test shows a forged POST with a missing head is still refused
- [x] A handler test shows a branch-listing failure renders the retry message, not "missing"
- [x] No mock change unless the message gets a new visible state; the PR says which

## Verification

`go test ./internal/handler/ -run 'PullNew'`, plus a seeded throwaway server: `/compare/main...nope` in both themes and
a normal create.

## Comments

2026-12-15 (wave 9 post-merge review): opened from the read-only review of the merged wave 9 PRs.

2026-12-15 (wave 9 pull create): done. `missingBranch` is now the branch check alone: the submit path calls it and
`CreateFromHead` computes the one comparison, while the preview calls it and then Compare. An empty or failed branch
listing is `errBranchListing`, logged by `listBranches`, and reads "Couldn't list branches, try again." on the preview,
in the submit error and as the reason the buttons are off. That is the one new visible state, so `mockups/pull_new.html`
gains `#listfail`. `/compare/main...nope` is the read-only compare page and 404s as before; the form's missing-head
state is `/pulls/new?head=nope`. Two form-error tests posted to a repository with no git directory and relied on the old
fail-open; they now use a seeded repository.
