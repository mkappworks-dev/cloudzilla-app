# Revert and cherry-pick

Created: 2027-01-01
Category: enhancement
Status: ready-for-agent

Roadmap stream 15. Docs to read first: [pr-merge](../../docs/pr-merge.md), [stacked-prs](../../docs/stacked-prs.md),
[signed-commits](../../docs/signed-commits.md), [private-branches](../../docs/private-branches.md),
[repo-rules](../../docs/repo-rules.md), [contributions](../../docs/contributions.md).

| Branch                | Worktree                         | PR title                                                             |
| --------------------- | -------------------------------- | -------------------------------------------------------------------- |
| `feat/commit-actions` | `.worktrees/feat+commit-actions` | `feat(pulls): revert a merged pull request and cherry-pick a commit` |

**(Q1)** to **(Q5)** refer to the decisions at the end.

## Problem Statement

- Undoing a merged pull request needs a clone, the right commit and, for a fast-forward or a rebase, the right range.
- Bringing one fix to a release branch needs a clone too.

## Solution

**Revert** on a merged pull request and on a commit, and **Cherry-pick** on a commit. Each writes one commit to a new
branch and opens a pull request. Nothing lands without that pull request being merged.

## User Stories

1. As a writer, I want to undo a merged pull request however it was merged, so that `main` works again.
2. As a writer, I want to undo one commit.
3. As a writer, I want to bring one commit to another branch.
4. As a writer, I want to know which files conflict, with nothing left behind.
5. As somebody on an invite list, I want my private commits to stay private when a colleague picks one.
6. As an administrator, I want branch rules, push rules, push protection, quotas and bans to hold here too.

## Implementation Decisions

### One operation

Both apply the change `from` → `to` on the tip of a target branch: a three-way merge with `from` as the merge base, the
target's tip as ours and `to` as theirs. It writes one commit whose only parent is the tip.

| Action                | from                         | to                           | Target                                       |
| --------------------- | ---------------------------- | ---------------------------- | -------------------------------------------- |
| Revert a pull request | the commit the merge left    | what the base was before it  | its base branch                              |
| Revert a commit       | the commit                   | its first parent             | a branch that holds it, the default one first |
| Cherry-pick a commit  | its first parent             | the commit                   | a branch that doesn't hold it                |

### What the base was before the merge

`merged_commit_sha` (R) is the base's tip right after the merge. `merged_base_sha` can't always be used: for a Stack
member it is the boundary of its own commits, which the base may never have held.

| How R looks                                                                    | It was       | Before it                                                                  |
| ------------------------------------------------------------------------------ | ------------ | -------------------------------------------------------------------------- |
| R is `merged_head_sha`                                                         | fast-forward | `merged_base_sha`                                                          |
| R's second parent is `merged_head_sha`                                         | merge commit | R's first parent                                                           |
| R and its first-parent ancestors copy the pull request's own commits, one each | rebase       | the parent of the oldest copy                                              |
| R has one parent and is no such copy                                           | squash       | R's first parent                                                           |

- A rebase copy keeps its author, author date and message, so those three identify it. The fast-forward row goes first,
  because a head can itself be a merge commit.
- A pull request of many commits gets one revert commit, whatever the method.
- **A pull request from a fork** reverts the same way: the base holds its commits.
- **A Stack member** reverts alone, out of the branch the Stack landed on. Its later members can make it conflict.
- Without the recorded commits (merged before migration 164, and some imports) there is no button, and the API answers
  `422`: "This merge wasn't recorded. Revert its commit instead."
- A base branch that is gone or no longer holds R answers `422`.

### Merge commits and the first commit

- A merge commit is reverted or picked against its first parent, as its page shows it. The dialog says so.
- A commit without a parent can be neither: there is no button, and the API answers `422`.

### Conflicts (Q1)

- Detection is the merge engine's. A file both sides changed is merged line by line, as the conflict resolver already
  does (`conflictsBetween`, `automaticResolution`). Only files that still overlap conflict.
- A conflict writes no ref and no pull request, and answers `422` with `conflicts`: every path. The dialog lists them
  with the commands to do it locally.
- An empty result answers `422`: the target "already has this change", or "no longer has this change" for a revert.
- Everything is worked out in memory (`openScratch`) until it is known to succeed.

### The dialog (Q2)

- A dialog with the target branch (cherry-pick and commit revert), the new branch's name, the title, the description and
  a draft switch. **Create pull request** does everything and opens the new pull request's page.
- Default branch names are `revert-pull-12`, `revert-1a2b3c4` and `cherry-pick-1a2b3c4`, with a number added when the name
  is taken. They never use the head branch's name, which a hidden fork would give away.
- Default titles: `Revert "<title>"`, `Reapply "<title>"` for the revert of a revert, and the commit's subject for a
  cherry-pick. They are cut to the length a title may have.
- Default descriptions: `Reverts #12`, `Reverts commit <sha>`, `Cherry-picks commit <sha>`.
- It is offered to people who can write to a repository that isn't archived or a mirror.

### The commit

| Action      | Author                                        | Message                                                                   |
| ----------- | --------------------------------------------- | ------------------------------------------------------------------------- |
| Revert      | the person who reverts, by `CommitAuthor`     | `Revert "<subject>"`, then `This reverts commit <sha>.` or the pull request |
| Cherry-pick | the original's author and author date         | the original's, then `(cherry picked from commit <sha>)`                  |

- The committer is the instance. It signs a revert. It signs a pick only when the original was verified, as a restack
  does, so that a pick can't carry an unverified commit past `require_signed_commits`.
- The person who picks is the pull request's author and the pusher.
- **Closing keywords:** `Revert "Fix #5"` must not close issue 5 again. `ParseClosingRefs` skips a quoted subject after
  `Revert`, in a title and in a message.

### Rules

Everything is checked before the branch exists. When opening the pull request fails after that, the branch is deleted at
the commit it was made with.

- `CanWrite`, the read-only check and `ContributionService`, asked before any branch is looked up.
- The storage quota, as for a web commit.
- Branch rules on the new name, push rules, push protection and the LFS pointer check, on the new commit.
  - A revert that brings a secret or a protected path back is refused.
  - The message pattern judges a picked message but not a revert's, which the server words.
  - A commit of a fork's open pull request can name LFS objects the repository lacks: refused.
- After it: `AfterScannedCommit`, and everything `CreatePull` does (webhooks, activity, code owners, Runs), moved into one
  function that both call. Joining a Stack stays as `PullService.create` does it.

### Private branches (Q3)

- The commit, the pull request and the target are read through the person's `RefView`. Hidden answers as missing.
- **A revert shows nothing new**, because its target must already hold the commit. On a private target the new branch
  holds private commits, so it joins that list by itself.
- **A pick is a new commit**, so no rule about commit ancestry sees that its content is private. `decideMove` therefore
  also asks which lists hold the picked commit, under the same lock. The new branch becomes private on that list, and
  merging it asks as any merge that publishes. Two lists are refused.
- **Reverting a pull request that stayed private after its merge** into a branch more people see: the title, number and
  branch name would tell about it. The defaults then come from the merge's commit, as for a commit revert.

### Trace on the original (Q4)

A `reverted` timeline event on the original pull request: "ada opened #20 to revert this". Its detail is the number,
shown only to those who see #20. `pull_events.type` has no constraint, so no migration is needed.

### API

| Route                                                         | Body, all optional unless marked                                       |
| ------------------------------------------------------------- | ---------------------------------------------------------------------- |
| `POST /api/v1/repos/{owner}/{repo}/pulls/{number}/revert`     | `branch`, `title`, `body`, `is_draft`                                  |
| `POST /api/v1/repos/{owner}/{repo}/commits/{sha}/revert`      | the same and `base_branch` (default branch)                            |
| `POST /api/v1/repos/{owner}/{repo}/commits/{sha}/cherry-pick` | the same and `base_branch` (required)                                  |

- `201` with the pull request. `403`, `404`, `409` (the branch name is taken, or a list of people changed meanwhile) and `422` as above.
- A token needs `repo:write`. `pulls:write` must not reach the first route, though it is under `/pulls/`: it creates a
  branch. The Workflow token reaches none of them.

## Testing Decisions

- Service tests on real repositories: each merge method, a Stack member by each method, a fork, a merge commit, a root
  commit, line-level merges, overlaps, an empty result, rename, mode change, deletion, a revert of a revert.
- Handler tests: each refusal leaves no branch and no pull request; scopes; bans; push rules; secrets; quota.
- Private branches: the picks above, and the new routes in `TestPrivateBranch_NoRouteLeaksIt`.

## Out of Scope

- Resolving a conflict in the browser, picking several commits at once, and reverting a whole Stack in one go.
- Reverting or picking into a fork, for people who can't write to the repository.
- Pushing straight to the target without a pull request.
- Reopening the issues that the reverted pull request closed.
- `cz` commands (Q5).

## Shared files

`internal/router/router.go`, `docs/api-reference.md`, `mockups/COVERAGE.md`. No migration.

## Decisions

Answered by the user on 2027-01-01.

1. **Q1.** A file that both sides changed merges line by line. Only overlapping edits conflict.
2. **Q2.** One dialog opens the pull request. A refusal leaves nothing behind.
3. **Q3.** A private commit picked onto a visible branch makes a private branch and pull request on the same list.
4. **Q4.** The original pull request's activity says that a revert was opened, to those who can see it.
5. **Q5.** No `cz` commands in this pull request.
