# Merge queue

Created: 2027-01-02
Category: enhancement
Status: ready-for-agent

Roadmap stream 17. Docs to read first: [pr-merge](../../docs/pr-merge.md), [stacked-prs](../../docs/stacked-prs.md),
[ci](../../docs/ci.md), [private-branches](../../docs/private-branches.md), [repo-rules](../../docs/repo-rules.md),
[signed-commits](../../docs/signed-commits.md).

| Branch             | Worktree                      | PR title                   |
| ------------------ | ----------------------------- | -------------------------- |
| `feat/merge-queue` | `.worktrees/feat+merge-queue` | `feat(pulls): merge queue` |

**(Q1)** to **(Q9)** refer to the decisions at the end.

## Problem Statement

- Two pull requests can each pass their checks and still break `main` together. Nothing tests them as they will land.
- The safe way today is Update branch, wait for the checks, and start again when somebody else merges first.

## Solution

A merge queue on a branch. People add pull requests to it instead of merging them. The server builds the commit that each
one would leave on the branch, on top of those ahead of it, and runs the checks on that commit. It then moves the branch
to exactly that commit.

Words used below:

- **Entry**: one pull request in the queue, or a Stack member with those below it.
- **Queue commit**: the commit an entry would leave on the base branch.
- **Ahead** and **behind**: earlier and later in the same queue.
- **Landing**: moving the base branch to an entry's queue commit.

## User Stories

1. As a maintainer, I want `main` to hold only files whose checks passed.
2. As a writer, I want to add my pull request and walk away.
3. As a writer, I want a failing pull request ahead of mine to cost me a re-test, not my place.
4. As somebody with a private pull request, I want the queue to tell others nothing about it that they can't see.
5. As an administrator, I want to limit what the queue costs, and to merge an urgent fix past it.

## Implementation Decisions

### Turning it on (Q2)

- **Merge queue** is a switch on a branch rule, with two numbers: how many entries are tested at once, and the time limit.
- A rule can match several branches. Each branch has its own queue.
- Saving the switch without a required check answers `422`: the queue would test nothing.
- Settings warn when no Workflow on the branch has `on: merge_group`. It is no error, because external CI may report.
- While it is on, a direct merge into the branch is refused on every path, Stacks included. `mergePull` decides, because
  every merge goes through it.
- An administrator can still merge at once when the rule has `allow_admin_bypass`. It is audited as any bypass.
- Pushes to the branch follow the rest of the rule, as today.

### Joining

The server checks everything a merge checks, and adds the entry at the end:

- write access, the merge allowlist, reviews, code owners, resolved threads and signatures
- the required checks on the pull request's head
- push rules, push protection, the LFS quota and a clean merge with the base branch
- no draft, no restack needed, no read-only repository

The entry stores who added it, the head commit, the method, the commit message and the answer about publishing. A
Workflow token can't add one, as it can't turn on auto-merge. A token needs `repo:write`.

### What is tested is what lands (Q8)

- The queue commit is built once, with its message, author, date and signature. Landing is a compare-and-swap of the base
  branch from the commit it was built on to the queue commit. Nothing is merged again.
- `merge`, `squash` and `rebase` work as on a direct merge, and the instance signs as it does there.
- A rebase puts several commits on the branch. The checks ran on the last one.
- `ff` isn't offered: it stops fitting as soon as anything else lands. Under `require_signed_commits` a queue therefore
  needs an instance signing key.
- With `merge`, a head that already holds the base lands as it is.
- An entry whose queue commit has the same files as its head isn't tested again when the required checks have passed on the
  head. This holds for each method. The server compares the trees. It reads the checks from the head then, also right before
  landing.

### Order, failure and limits (Q6)

- The first entry is built on the base branch, each other one on the queue commit ahead of it. At most N are built at once;
  the others wait.
- An entry lands when its required checks have passed and everything ahead of it has landed.
- A failed check settles an entry only when nothing is ahead of it any more. Until then the cause can be an entry ahead.
- An entry that leaves takes its effect with it: those behind are built again without it, and their old Runs are cancelled.
- A conflict with an entry ahead waits in the same way. A conflict with the base branch itself removes the entry.
- A base branch that moved in any other way has every entry built again.
- **Time limit**: an entry leaves when a required check hasn't reported in time. The reason names the check. The time starts
  when its queue commit is built.
- **Cost**: a landing rebuilds nothing, and a removal at most the N - 1 entries built behind it. So K entries make at most
  N × K builds. Each outside push to the base branch adds up to N.
- Queue Runs aren't cancelled by `ci.max_queued_runs_per_repo`, which would fail an entry for no fault of its own.

### Whose rights count (Q3)

The person who added the entry. Every condition under [Joining](#joining) is asked again right before landing, against
that person. Checks are then read from the queue commit, not from the head. The queue never uses an admin bypass.

An entry leaves the queue, with the reason, when:

| What happened                                                                                     | When it is noticed     |
| ------------------------------------------------------------------------------------------------- | ---------------------- |
| The head moved, also by a maintainer's push to a fork                                             | At once                |
| The pull request became a draft, closed, was deleted, or changed its base                         | At once                |
| An approval was withdrawn or dismissed, changes were requested, or a thread opened under its rule  | At once                |
| The person lost write access, the allowlist entry or their account, or was banned                 | Next look, or landing  |
| The method was switched off, or the rule asks for more                                            | Next look, or landing  |
| The queue was switched off, the base branch was deleted, or the repository became read-only       | Next look, or landing  |
| A check failed or reached the time limit                                                          | See above              |
| Somebody with write access removed it                                                             | At once                |

The person and the author get a notification, unless they removed it themselves.

### Auto-merge (Q7)

- On a branch with a queue, auto-merge adds the pull request to the queue once it is ready. The button says so.
- Joining turns auto-merge off. Otherwise a pull request that fails in the queue would join again for ever.
- An entry made this way is judged by push rules as nobody, as auto-merge is today.
- **Found on the way:** only a status posted through the API and a review wake auto-merge. A Run on our own runners ends
  without waking it. The queue needs that signal too, so this stream adds it for both.

### Stacks

- Adding a Stack member adds those below it in one entry, which lands whole or not at all, with one Run for all of them.
- A push to any of those members removes the entry. Members above stay open and are restacked after landing, as today.

### One worker

- One background job per server looks at each queue that has entries, every few seconds and when something wakes it.
- A lock in Postgres lets only one process work on a queue. A crash releases it.
- An entry is marked as landing before the branch moves. After a crash the next look finds that mark. If the branch holds
  the queue commit, it does the rest of the merge. If not, it lands the entry again.
- So a restart loses nothing: entries stay, Runs go on, and the next look decides from the database and Git.
- Every ref move is a compare-and-swap, so a push or a bypassing merge in between only causes a rebuild.
- The merge moves from `internal/handler` to a service. The worker needs it, and a service can't call a handler.

### CI (Q1)

- The event is `merge_group`, GitHub's name, with the type `checks_requested`. It has no path filter.
- `github.ref` is `refs/queue/<pull request number>`, and `github.sha` the queue commit.
- The Run belongs to the entry's pull request, so its visibility and deletion follow. It is triggered by who added it.
- Caches: it reads those of the base and default branches, and saves none.
- Environments: it counts as neither branch nor tag, as a pull request's Run does.

### Refs

- `refs/queue/<number>` holds the queue commit while the entry is built. It goes when the entry leaves.
- It is hidden wherever `refs/pull/` is: the branch and tag lists, clones, push mirrors, forks, template copies, search and
  statistics. Nobody can push to `refs/queue/`. No `push`, `create` or `delete` webhook names it.
- `RefView` shows it to those who see the pull request.

### Fork pull requests (Q4)

- A Run whose commit holds a fork's unlanded changes has no secrets, a token that only reads, and no caches.
- Adding the entry by hand approves the Run for that one head commit, and the dialog says so. Through auto-merge, a writer
  must have approved a Run of that head before. Otherwise the pull request doesn't join.
- An entry from this repository isn't built on a fork's: it waits until the fork's has landed. So its checks never fail for
  lack of a secret, and a fork's code never runs beside one.

### Private branches (Q5)

- An entry is built on those ahead only if everybody who sees it can see them too. Otherwise it waits until they landed.
  So nobody finds private commits in a Run, a log or a queue commit.
- The queue shows a hidden entry as "A private pull request", with its place and nothing else. The API has the same.
- Adding asks about publishing, as auto-merge does, and stores the answer with its audience. Landing reads it under the ref
  lock. When the audience changed, the entry leaves.
- **Make private** on a queued branch removes its entries first.

### API and `cz` (Q9)

| Route                                                     | What it does                                       |
| --------------------------------------------------------- | -------------------------------------------------- |
| `POST /api/v1/repos/{owner}/{repo}/pulls/{number}/queue`   | Adds: `merge_strategy`, title, message, publishing |
| `DELETE /api/v1/repos/{owner}/{repo}/pulls/{number}/queue` | Removes                                            |
| `GET /api/v1/repos/{owner}/{repo}/queue?branch=main`       | The entries, with state and queue commit           |

- `PATCH …/pulls/{number}` with `state=merged` answers `422` and names the queue route. It never queues by itself, because
  a script would take the `200` for a merge.
- `cz pr merge` adds to the queue on such a branch and says so.
- Webhook: `pull_request` with the actions `enqueued` and `dequeued`, never for a private pull request.

### Pages

Approved by the user as mocked, on 2027-01-02:

- the merge box: add, place in the queue, its Run, remove
- a queue page per branch, linked from the merge box and the pull request list
- the branch rule's settings, with an Edit button on each rule
- a Queued badge on lists, `queued` and `unqueued` lines in Activity, and the event on the Actions tab

### Storage

Migration `225`: the three columns on `branch_protections`, and `merge_queues`, `merge_queue_entries` and
`merge_queue_entry_pulls`. A pull request is in one entry at most. `DeletionStore.Purge` covers the new tables.

### Stream 19

A push by grant is refused while another open pull request from the branch is in a queue, as it is for auto-merge.

## Testing Decisions

- The commit on the base branch is the one whose statuses passed, for each method, signed and unsigned.
- No second Run for an entry with the files of its head, for each method; a Run when the base moved or a check hasn't
  passed on the head.
- Each row of the table of endings; a failure at the front, in the middle and with the cause ahead.
- Two workers at once; a stop before and after the branch moves; a push and a bypassing merge during landing.
- Secrets, token and caches of a fork's entry; an own entry behind it; an unapproved head through auto-merge.
- Private entries ahead and behind, and the new routes in `TestPrivateBranch_NoRouteLeaksIt`.
- `refs/queue/` in every listing that hides `refs/pull/`, and a push to it.

## Out of Scope (Q9)

- A webhook that asks external CI to test a queue commit. External CI can read it from the API and post a status.
- Testing several pull requests in one Run, jumping the queue and pausing it.
- A queue for an organization, or in the settings of a user.

## Shared files

`internal/router/router.go`, `internal/service/services.go`, `internal/store/stores.go`, `docs/api-reference.md`,
`docs/configuration.md`, `mockups/COVERAGE.md`, `mockups/index.html`. Migration `225`. `pull_handler.go` and
`stack_merge.go` shrink, so this starts after stream 19 has merged.

## Decisions

Agreed by the user on 2027-01-02, as recommended.

1. **Q1.** The event is `merge_group`. The refs are `refs/queue/<number>`, hidden wherever `refs/pull/` is.
2. **Q2.** Nobody merges directly into a branch with a queue, except an administrator whose rule allows admin bypass. The
   queue needs at least one required check.
3. **Q3.** The rights of the person who added the entry count, and are asked again right before landing. The queue uses no
   admin bypass.
4. **Q4.** A fork's Run in the queue gets no secrets and a token that only reads. Adding it by hand approves that one
   commit. Entries of this repository wait until the fork's has landed.
5. **Q5.** An entry isn't built on one that its readers can't see. Others see "A private pull request" and its place.
6. **Q6.** 3 entries at once and 60 minutes by default, both set on the branch rule. A failed entry leaves once nothing is
   ahead of it.
7. **Q7.** Auto-merge adds the pull request to the queue once, then turns itself off. A finished Run wakes auto-merge too.
8. **Q8.** Merge commit, squash and rebase, chosen for each pull request. No fast-forward. An entry with the same files as
   its head, whose required checks have passed, gets no second Run. The commit on the branch then has no statuses of its
   own from before the merge, and a check of the commit message hasn't read the final one.
9. **Q9.** Out: a webhook for external CI, several pull requests in one Run, jumping the queue, pausing. In: `cz pr merge`.
