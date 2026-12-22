# Stacked pull requests

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent

Design: the choices are under [UI](#ui-u1u5) and drawn in the standing mocks (`mockups/pr.html#merge=stack`). Decision record:
[ADR 0012](../../docs/adr/0012-stacks-are-stored-and-restacked-by-the-server.md). Docs to read first:
[pr-merge](../../docs/pr-merge.md), [access-control](../../docs/access-control.md), [cli](../../docs/cli.md),
[webhooks](../../docs/webhooks.md), [signed-commits](../../docs/signed-commits.md). Vocabulary: Stack, Bottom of the
stack, Parent / Child, Restack and Needs restack in [GLOSSARY.md](../../GLOSSARY.md).

| Branch             | Worktree                      | PR title                                                          |
| ------------------ | ----------------------------- | ----------------------------------------------------------------- |
| `feat/stacked-prs` | `.worktrees/feat+stacked-prs` | `feat(pulls): stacked pull requests, server restack and cz stack` |

One PR for every ticket, each ticket one or more commits on the branch.

## Problem Statement

A developer who splits a change into reviewable pieces can open pull request B with its base set to pull request A's
branch, and nothing else helps them. Neither page says the two belong together, so a reviewer opening B doesn't know
it depends on A. Merging A with **Delete branch on merge** on deletes B's base branch and leaves B pointing at a branch
that no longer exists. Even when the branch survives, B still targets A's branch instead of `main`, and after a squash
merge B's diff shows A's commits again until the author rebases it by hand. Merging a stack means visiting each pull
request in order, and keeping the branches rebased on each other is all manual `git rebase --onto` work.

## Solution

A **Stack** is a chain of open pull requests in one repository, each based on the head branch of the one below. The
server stores it. A pull request opened on another open pull request's head branch joins that pull request's Stack, and
`cz stack submit` creates and extends Stacks from a local chain of branches.

Every pull request in a Stack shows the chain: a **Stack** section at the top of the Conversation tab's sidebar, and a
chain strip under the title on the other tabs. The pull request list marks stacked pull requests with a "2/3" chip.

Merging a pull request in the middle of a Stack merges every pull request below it too, bottom-up, all or nothing, one
commit set per pull request. When a Parent merges or is closed, the server moves its Child's base to the Parent's base
and **Restacks** the chain above: each member's own commits are replayed onto the new tip of the one below, up to the
first that can't be. Approvals survive a Restack that leaves the diff unchanged. A Restack the server can't do (a
conflict, a merge commit in range, a protected branch) marks that member **Needs restack**, to be fixed locally with
`cz stack sync`. When a Parent gets new commits, its Children show a **Restack** row in the merge box.

`cz stack create`, `submit`, `sync` and `view` manage the local branches.

## User Stories

1. As an author, I want to open a pull request on top of my other open pull request's branch and have the forge link
   them, so that reviewers see the dependency.
2. As a reviewer, I want to see the whole stack on any pull request in it, so that I know what it builds on and what
   builds on it.
3. As a reviewer, I want to jump to the pull request below or above, so that I can review the stack in order.
4. As a reviewer, I want each pull request's Files tab to show only its own changes, so that I review each piece once.
5. As a maintainer, I want merging a pull request to also merge the ones below it, so that I can land a stack in one
   action.
6. As a maintainer, I want a stack merge to land nothing if any pull request in it can't merge, so that `main` never
   holds half a stack.
7. As a maintainer, I want each pull request in a merge to pass its own approvals and checks under `main`'s rules, so
   that stacking is no way around review.
8. As an author, I want the pull requests above a merged one to target `main` and be restacked afterwards, so that none
   points at a deleted branch or needs a click per layer.
9. As an author, I want the pull request above a squash-merged one to show only its own commits, so that its diff stays
   readable.
10. As an author, I want approvals on my pull request to survive a restack that didn't change its diff, so that a merge
    lower down doesn't cost me my reviews.
11. As an author, I want a clear "Needs restack" state with its reason and the command to run when the server can't
    restack, so that I know how to fix it.
12. As an author who pushed new commits to a lower pull request, I want a Restack button on the ones above, so that I
    can bring them up to date without a local rebase.
13. As an author, I want closing a pull request in the middle of a stack to keep the ones above it open, retargeted and
    without its commits, so that abandoning one piece doesn't lose the rest.
14. As an author, I want a draft in my stack to block merging anything above it, so that unfinished work can't land
    underneath.
15. As a maintainer, I want auto-merge on a stacked pull request to wait for everything below it, then merge them
    together, and to fire when the last pull request below becomes ready.
16. As a reviewer, I want the timeline to say when a pull request joined or left a stack, had its base changed, was
    restacked or needs restacking, so that I know why its branch was rewritten.
17. As an integrator, I want webhook actions for these events, so that bots can follow a stack.
18. As a developer, I want `cz stack create <branch>` to start a branch on top of my current one and remember the
    chain.
19. As a developer, I want `cz stack submit` to push every branch in my stack and open or update its pull requests.
20. As a developer, I want `cz stack sync` to drop merged branches and bring the rest up to date with what landed and
    what the server restacked, stopping on a conflict.
21. As a developer, I want `cz stack view` to show my stack and each pull request's state.
22. As a user scanning the pull request list, I want stacked pull requests marked with their place in the stack.

## Implementation Decisions

### Model

- Migration 176 (re-check after merging main): `pull_stacks (id, repo_id, created_at)` and on `pull_requests`:
  `stack_id` (nullable FK, `ON DELETE SET NULL`), `stack_position` (1 is the Bottom of the stack), `stack_base_sha`,
  `needs_restack` (boolean) and `restack_reason` (text: the conflicting path, "merge commit", or the protection rule's
  pattern). A unique index on `(stack_id, stack_position)` keeps the chain a chain.
- `stack_base_sha` is the Parent commit a member was last built on: at joining, the merge base of the two branches. The Bottom has none (empty).
- A Stack has two or more members. When a merge or close leaves one, the Stack is dissolved (`stack_id` cleared) and an
  `unstacked` event recorded.
- Members are open, same-repository pull requests only: `!pr.CrossRepo`, not a `head_repo_id` test, which misreads
  older rows. A pull request from a fork never joins.
- Invariant enforced on every write: a member's `base_branch` is the previous member's `head_branch`, and the Bottom's
  base is not another member's head. `StackService` owns all writes; nothing else touches the columns.

### Joining

- `PullService.Create`: when the new pull request's base is the head branch of an open, same-repository pull request P
  that has no Child, it joins P's Stack, or a new Stack is made of P and it. `stack_base_sha` is its merge base with P. If P
  already has a Child, or P is closed, the new pull request stays out (chains only). So does one whose author can't
  write to the repository, since opening a pull request needs only read access. So does one whose base is the default
  branch or a protected one: a feature opened on `main` must not stack on an open `main` → `production` pull request.
- `POST /api/repos/:owner/:repo/stacks` with an ordered list of pull request numbers creates a Stack or extends one at
  the top; refused with `422` naming the first member that breaks the invariant. `cz stack submit` uses it.
- A reopened pull request doesn't rejoin.
- No web control to change a pull request's base or add it to a Stack.

### Restack engine

- `CodeService.RestackBranch(repo, child, oldBase, newBaseTip, pinnedHead)`: lists the Child's own commits with
  `commitRange(oldBase, childHead)` and replays each onto `newBaseTip` with `mergeTreesNoConflict`, like
  `RebaseMergePullRequest`. Authors and messages are kept, the committer is the instance and commits are
  instance-signed (ADR 0002). The Child's branch moves through `gitref.Move` pinned to the head it read.
- `oldBase` is the Child's `stack_base_sha`, not the merge base with the Parent, so a force-pushed Parent doesn't make
  the Child replay the Parent's old commits.
- A restack is a non-fast-forward rewrite. If the Child's head branch matches a protection rule with
  `block_force_push`, or the repository is read-only (`ContentReadOnly`, a mirror), the server doesn't rewrite it.
- **Needs restack** is set, with `restack_reason`, when the server can't restack: a conflict (the path), a merge commit
  in range, or a protected or read-only branch. No branch moves. `ErrRefMoved` (the author pushed meanwhile) leaves the
  Child out of date with no state change.
- A successful Restack clears `needs_restack`, sets `stack_base_sha` to the new base tip, and runs the after-push path
  as Update branch does (`PushService.AfterWebCommit`: `synchronize` webhook, CI). Required checks are per commit, so a
  restacked member needs its checks to pass again before it can merge.
- **Cascade**: after a Parent merges or is closed, the server restacks the lowest member above, then the one above that
  onto its new head, and so on up the chain. It stops at the first member that can't be restacked; the members above it
  stay out of date.

### Approvals

- Before a Restack the Child's diff against its base is fingerprinted (each changed file's path, mode and content, before and after). When the
  fingerprint after matches, every review whose `commit_sha` was the old head moves to the new head, so
  `ignore_stale_approvals` still counts it. Otherwise reviews are left alone and go stale as after a push.

### Merging

- The multi-PR merge is `mergeStack`, which the `mergePull` handler calls for a stacked pull request, over
  `CodeService.MergeStack`; a pull request outside a Stack merges exactly as today.
- Merging member N merges members 1..N in order. Each member's head is resolved and pinned once, as `mergePull` does
  for one. Each is checked as a copy whose `BaseBranch` is the Bottom's base, so `CheckMerge` and `mergeBlocks`
  (signed commits, linear history) read the Bottom's base branch protection, with its own reviews and checks. The
  strategy must be allowed by the repository (`AllowsStrategy`). A draft or any refusal answers `422` naming the member
  and reason, and nothing moves.
- The existing strategy helpers resolve refs and move the base themselves, so in-memory variants are added that build
  the merge on a given tip and return it without moving anything. Member k is built on member k-1's result, with
  member k-1's head as its merge base (not `main`'s old tip): squash and merge commit give one commit per member,
  rebase replays each member. The base branch then moves once, with `gitref.Move` pinned to the tip it started from.
- Per member: `merged_base_sha` is member k-1's head (the Bottom's: the base tip it was built on), `merged_head_sha` its
  own head, `merged_commit_sha` its result, so each member's Commits and Files tabs show only its own changes.
- `mergePull`'s side effects run per member: state, recorded SHAs, LFS links, the merged event, webhook and
  notification, and closing referenced issues. Closing keywords apply when the Bottom's base is the default branch (a
  member's own base never is). Push workflows and push mirrors run once, for the moved base. Reuse `mergePull`'s tail
  rather than copying it.
- Fast-forward is offered only when every member is a fast-forward of the one below and the Bottom of its base.
- Members above N: the lowest one's base moves to the Bottom's base, then the cascade restacks the chain (the merging
  user as actor). A failed restack leaves the base moved, which is the correct base anyway.
- With **Delete branch on merge**, branches are deleted only after the cascade. `deletePullHead` also refuses a branch
  that is an open stacked pull request's base, as it already refuses one that is another open pull request's head.
- Update branch is hidden on every member but the Bottom; their out-of-date row replaces it. The Bottom keeps it, and
  the server never rebases the Bottom onto its base.

### Auto-merge

- Auto-merge armed on member N fires when N and every member below can merge, and merges 1..N together.
- `tryAutoMerge` runs for every armed member above a member whose check or review changed, not only for that member.
- Auto-merge stays armed when a member below merges, is closed or the Stack dissolves; the group is recounted from what
  is left. A draft below blocks it without disarming it. The existing disarm rules still apply.

### Closing and branches

- Closing member N removes it from the Stack. Its Child's base moves to N's base, and the cascade restacks it with
  `oldBase` = N's head, so N's commits leave the Child. A conflict marks it Needs restack.
- A push to a Parent's branch changes nothing stored. A Child is "out of date" when its branch lacks
  commits of its Parent's, computed when the page renders. The Bottom is never out of date.
- `CodeService.DeleteBranch` callers (the Branches page and API) refuse a branch that is an open stacked pull request's
  base, as for delete-on-merge.

### Permissions and scopes

- Restack button and `POST /api/repos/:owner/:repo/pulls/:number/restack`: `CanWrite`, token scope `repo:write` only.
  `internal/middleware/scope.go` gets an explicit `restack` case beside `update-branch`, since every other `pulls`
  write admits `pulls:write`.
- `POST …/stacks`: `pulls:write` or `repo:write`; `stacks` is added to `repoContentResources` and routed to
  `pullScopes`. `GET …/pulls/:number/stack`: `repo:read`.
- A server Restack during a merge or close acts as the user who merged or closed.

### Timeline and webhooks

- New pull request events: `stacked` (on #N), `unstacked`, `base_changed` (from → to), `restacked` (old → new head,
  "approvals kept" when moved) and `needs_restack` (with the reason).
- New `pull_request` webhook actions with the same names, `base_changed` carrying `before` and `after` base names.

### UI (U1–U5)

- U1, Conversation tab: option A, a **Stack** section first in the sidebar: members top to bottom, state icon, number,
  the current one highlighted, the base branch last. Files, Commits and Checks tabs: option B, the chain strip under the
  title.
- U2, merge box: "Ready to merge N pull requests" with the numbered members and what happens to the ones above; button
  label "Squash and merge 2"; a "pull request below this one can't merge" state with the merge button disabled and
  auto-merge offered.
- U3, merge box rows: "out of date" with a Restack button, and Needs restack in red with its reason and
  `cz stack sync`.
- U4, pull request list: option A, a "2/3" chip after the title, its title the whole chain.
- U5, timeline: the five events above.

### CLI

- `cz stack create <branch>`: `git switch -c <branch>` from the current branch, then git config
  `branch.<branch>.czParent` (the parent branch) and `branch.<branch>.czParentSha` (the parent's head).
- `cz stack submit`: from the Bottom up, push each branch (`--force-with-lease`), open its pull request if it has none
  (base = its parent branch, title from the first commit), then `POST …/stacks` with the order.
- `cz stack sync`: fetch; refuse, naming the branches, if any local branch has commits its remote doesn't. Read the
  Stack from the server and rewrite local config to match. Delete local branches whose pull request merged. A branch
  the server already restacked (its remote moved and holds the new base) is reset to its remote. The rest are rebased
  bottom-up with `git rebase --onto <new base> <czParentSha> <branch>`, stopping on a conflict with the command to
  continue (`git rebase --continue`, then `cz stack sync` again). Push what was rebased.
- `cz stack view`: the chain with each pull request's number, state, checks and review status.
- The local `git` binary, as `cz pr` already uses (`cmd/cz/pr.go`).

### Mocks and docs

- `mockups/pr.html`: the Stack section, the merge box stack states and restack rows (as `data-when` states), the
  timeline events. `pr_files.html`, `pr_commits.html`, `pr_checks.html`: the strip. `pulls.html`: the chip. Update
  `COVERAGE.md` and `index.html`, and delete `pr_stack_options.html` in the same PR.
- New `docs/stacked-prs.md`, linked from the subsystem list in `CLAUDE.md`. Each ticket updates the docs of its area:
  `pr-merge.md`, `access-control.md`, `api-reference.md`, `webhooks.md`, `cli.md`.

## Testing Decisions

- Integration tests for `RestackBranch` after a Parent merged by each of the four strategies, after a force-pushed
  Parent, on a conflict, on a merge commit in range, on a protected head branch, and on a Child pushed meanwhile; the
  cascade over three members, stopping at a conflict.
- `mergeStack`: three members merged from the top and the middle, each strategy, with each member's recorded range
  holding only its own commits; a failing check or draft on member 1 refuses with nothing moved; protection taken from
  the Bottom's base; a disallowed strategy refused; closing keywords in a member above the Bottom close their issue.
- Approvals: kept when the diff is unchanged, stale when it changed.
- Auto-merge on the top fires when member 1's check goes green.
- Delete branch on merge: the Child's base moves before the Parent's branch is deleted; deleting a stacked base by hand
  is refused.
- Close in the middle; dissolving a two-member Stack; joining on create, including the second-Child refusal, a closed
  Parent and a fork pull request.
- Scope tests for the new routes.
- `cz stack` end to end against a real server with real `git`, on the cz real-server harness.
- Router page checks for the four tabs with a stacked pull request; visual checks of mock and real pages at 1440 in
  light and dark.

## Out of Scope

- Trees (a Parent with two Children) and pull requests from forks.
- Changing a pull request's base from the web UI.
- Rebasing the Bottom onto its base on the server.
- A merge queue, and CI that runs per Stack instead of per pull request.
- Following a Parent head branch renamed by hand; the Stack breaks and `cz stack submit` rebuilds it.
- `cz stack up/down/move/split/restack`.

## Further Notes

- `mergePull` currently lives in `internal/handler/pull_handler.go`, and the multi-merge
  beside it: both use the same checks and side effects.
- GitHub ships the same model (server record, chains only, cascading restack), generally available since 2026-10-06.

## Tickets

| #   | Ticket                                                                                            | Blocked by |
| --- | ------------------------------------------------------------------------------------------------- | ---------- |
| 01  | [Stack model, joining and the stacks API](./issues/01-stack-model-and-joining.md)                 | —          |
| 02  | [Stack events and webhook actions](./issues/02-stack-events-and-webhooks.md)                      | 01         |
| 03  | [Restack engine, cascade and approvals](./issues/03-restack-engine.md)                            | 02         |
| 04  | [Merging a stack from any member](./issues/04-merge-through.md)                                   | 03         |
| 05  | [Closing a member, out of date, auto-merge triggers](./issues/05-close-out-of-date-auto-merge.md) | 04         |
| 06  | [Stack UI on pull request pages and the list](./issues/06-stack-ui-and-mocks.md)                  | 05         |
| 07  | [cz stack create, submit, sync and view](./issues/07-cz-stack.md)                                 | 04         |
| 08  | [Stacked pull requests subsystem doc](./issues/08-stacked-prs-doc.md)                             | 06, 07     |

07 can run beside 05–06; the rest land in order so the migrations and event types number in sequence.

## Comments
