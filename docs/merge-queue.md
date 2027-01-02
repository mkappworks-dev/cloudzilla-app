# Merge queue

A merge queue belongs to one branch. People add pull requests to it instead of merging them. The server builds the
commit that each one would leave on the branch, on top of those ahead of it, and runs the required checks on that
commit. Then it moves the branch to exactly that commit. So two pull requests that each pass alone can't break the
branch together.

[ADR 0023](./adr/0023-a-merge-queue-lands-the-commit-it-tested.md) has the reasons.

- **Entry**: one pull request in a queue, or a [Stack](./stacked-prs.md) member with those below it.
- **Queue commit**: the commit that an entry would leave on the base branch.
- **Ahead** and **behind**: earlier and later in the same queue.

## When to use one

| Situation                                                       | Use                                                                                       |
| --------------------------------------------------------------- | ----------------------------------------------------------------------------------------- |
| Several people merge into one branch, and CI takes minutes      | A merge queue: nobody has to update a branch and wait again after somebody else's merge   |
| One change is too big for a review, so it is split into a chain | A [Stack](./stacked-prs.md). Its members can go through a queue together                  |
| One person merges now and then                                  | Neither: [auto-merge](./pr-merge.md#merge-flow) merges each pull request once it is ready |

## Turning it on

1. Open Settings, **Branch protection**, and add or edit a rule.
2. Name the required status checks. A queue without one is refused with `422`, because it would test nothing.
3. Turn on **Use a merge queue**, and set the two numbers.
4. Add `merge_group:` to `on:` in the Workflow that reports these checks:

```yaml
on:
  pull_request:
  merge_group:
```

| Setting            | Default    | Range     | Meaning                                                            |
| ------------------ | ---------- | --------- | ------------------------------------------------------------------ |
| **Tested at once** | 3          | 1 to 10   | How many entries, from the front, have a queue commit and its Runs |
| **Time limit**     | 60 minutes | 5 to 1440 | How long the first entry may wait for a required check             |

A rule with a pattern gives each branch that it matches a queue of its own. Settings and the queue page warn when no
Workflow on the branch runs on `merge_group`. This is only a warning, because external CI can
[report too](#external-ci).

While the queue is on, nobody merges straight into the branch: not with the button, the API, `cz` or a Stack. The
refusal is a `422`. A repository admin still can when the rule has **Let repository admins bypass these rules**. The
merge box then shows **Merge without the queue**, and the audit log gets a `branch_protection.bypass` entry. Pushes
follow the rest of the rule, so turn on **Require a pull request** to close that way too.

## Joining

**Add to merge queue** takes the place of the merge button. The server asks for everything that a merge asks for:

- write access, and a place on the merge allowlist
- reviews, code owners, resolved conversations and signatures
- the required checks on the pull request's own head
- [push rules](./repo-rules.md#push-rules), [push protection](./secret-scanning.md) and the LFS quota
- a clean merge with the base branch

So the required checks must report on `pull_request` and on `merge_group`. The queue never uses an admin bypass, not
even for an admin who adds.

- **Method:** a merge commit, a squash or a rebase, chosen for each pull request. A fast-forward isn't offered, because
  it stops fitting when anything else lands. With a merge commit, a head that already holds the base lands as it is.
- **Commits:** the page adds only [the commits that it shows](./pr-merge.md#merge-flow), for a Stack also those of every
  member below. When one of these heads has moved, the answer is `409` and nothing is added.
- **Auto-merge:** on a branch with a queue its button says **Add to queue when ready**. Once the pull request is ready,
  it joins the queue and auto-merge turns off. So one that fails in the queue doesn't join again by itself. A queue
  takes a pull request from a fork only at the commit that [auto-merge is on for](./pr-merge.md#auto-merge-from-a-fork).
  It can't fast-forward, so auto-merge armed with that method before the branch had a queue turns off with a
  notification.
- **Stacks:** a member joins with every member below it, as one entry. They land together or not at all. Members above
  stay open and are [restacked](./stacked-prs.md#after-a-merge) afterwards.
- **Tokens:** adding and removing need `repo:write`. A [Workflow token](./ci.md#the-workflow-token) can't add.

Nobody can change the order. To move a pull request to the end, remove it and add it again.

## Testing and landing

The first entry is built on the base branch, and each other one on the queue commit ahead of it. An entry lands when its
required checks have passed and nothing is ahead of it. Landing moves the branch to the queue commit, with the message,
author, date and signature it was tested with. Nothing is merged again.

| What happens                        | What the queue does                                                                          |
| ----------------------------------- | -------------------------------------------------------------------------------------------- |
| A check of the first entry fails    | The entry leaves. Those behind it are built and tested again without it                      |
| A check of a later entry fails      | It waits, because an entry ahead can be the cause. It is tested again if one of those leaves |
| A required check never reports      | The first entry leaves after the time limit. The reason names the check                      |
| It conflicts with an entry ahead    | It waits, and is tried again when one of those merges or leaves                              |
| It conflicts with the base branch   | It leaves once it is first                                                                   |
| Somebody else moves the base branch | Every entry is built and tested again                                                        |

**The same files aren't tested twice.** When the queue commit has the same files as the pull request's head, and the
required checks passed on that head, the entry starts no Run. This is the usual case for one that is up to date and
first in the queue. Two things are given up for the time it saves:

- The commit on the branch has no check results from before the merge.
- A check that reads the commit message or the number of commits hasn't seen the final ones.

**Cost.** A landing builds nothing again. An entry that leaves costs at most the entries built behind it. So K entries
make at most K times **Tested at once** builds, and each push to the base branch adds up to that number.

## Why an entry leaves

The server asks for everything under [Joining](#joining) again on every look and right before landing. It asks about the
person who added the entry. An entry leaves when:

- a check failed or reached the time limit, as above;
- a pull request in it has new commits, became a draft, closed, was deleted or changed its base;
- a review was withdrawn or dismissed, somebody requested changes, or a conversation opened that the rule wants
  resolved;
- the person who added it lost write access, the allowlist entry or their account, or can't see it any more;
- the method was turned off, or the rule asks for more than before;
- the queue was turned off, the base branch was deleted or the repository became read-only;
- somebody who can see the top pull request of a Stack [can't see all that is below it](#private-branches) any more;
- somebody with write access removed it.

The pull request stays open. Its merge box and its Activity give the reason. Its authors and the person who added it get
a `merge_queue_left` [notification](./notifications.md), except whoever removed it.

## CI

The event is `merge_group`, GitHub's name, with the type `checks_requested`. It takes no `branches` or `paths`.

| In a Run                             | Value                                                                  |
| ------------------------------------ | ---------------------------------------------------------------------- |
| `github.event_name`                  | `merge_group`                                                          |
| `github.ref`                         | `refs/queue/<number>`, with the number of the entry's top pull request |
| `github.sha`                         | The queue commit                                                       |
| Triggered by                         | The person who added the entry                                         |
| [Caches](./ci.md#dependency-cache)   | Reads those of the base and default branches. Saves none               |
| [Environments](./ci.md#environments) | Counts as neither a branch nor a tag, like a pull request's Run        |

- `ci.max_queued_runs_per_repo` never cancels these Runs, because that would fail an entry for no fault of its own.
- **`concurrency` needs the ref in its group.** With a fixed group and `cancel-in-progress`, the Runs of two entries
  cancel each other. A cancelled Job counts as failed. Use `group: ${{ github.workflow }}-${{ github.ref }}`.
- **An entry lands once its required checks pass.** Its other Jobs go on, and report on the commit that is now on the
  branch. When an entry leaves without merging, its open Runs are cancelled.

`refs/queue/<number>` exists while the entry has a queue commit. It is hidden like `refs/pull/` from clones, lists,
mirrors, forks and search ([git-transport](./git-transport.md#after-a-push)). Nobody can push to it.

### External CI

External CI gets no webhook for a queue commit. It can read `commit_sha` of each entry from
[`GET .../queue`](./api-reference.md#merge-queue) and [post a status](./api-reference.md) on that commit.

### Pull requests from a fork

This also covers a pull request of this repository whose head commit isn't the tip of its
[head branch](./ci.md#pull-requests-from-this-repository).

A Run whose commit holds changes from a fork gets no secrets, a token that only reads, and no caches. It starts without
waiting, so somebody has to approve it before:

- **Adding on the page** approves Runs of the commits that the dialog names, for a Stack also of members below. Read the
  changes first. When a commit needs an approval and the dialog didn't name it, the answer is `409` and nothing is
  added. The same holds when a head has moved since.
- **Adding through the API with a login session** approves Runs of the commits that the request names as `head_sha` and
  `stack_head_shas`, and of no other. When another one needs an approval, the answer is `422` and nothing is added.
- **Adding with a token**, and so with `cz`, approves nothing. Somebody must have approved a Run of the same head.
- **Auto-merge** approves nothing either, so the pull request doesn't join before such an approval.
- **No approval is needed** when no Workflow on the branch or in the change runs on `merge_group`. The entry leaves if
  the branch gets such a Workflow later. Until it has merged or left, every other entry waits behind it.
- **An entry from this repository waits** until every fork's entry ahead has merged or left. So a fork's code never runs
  beside a secret, and no check fails for lack of one.

A commit that maintainers pushed to a fork ([edits by maintainers](./pr-merge.md#edits-by-maintainers)) is treated the
same way inside that fork.

## Private branches

- An entry is built only on entries that everybody who sees it can see too. Otherwise it waits until those have merged
  or left. So no Run, log or queue commit shows private commits to somebody new.
- Everybody who can see the top pull request of a Stack sees its queue commit and its Runs. So the Stack joins only when
  they can also see every member below and the branch that it lands on. Otherwise adding it is refused.
- The queue checks this again on every look. An entry that no longer passes leaves: its queue commit is deleted and its
  open Runs are cancelled. Runs that finished before stay, because their readers could see the commits then.
- An Activity line or a webhook gives no reason that names something private in the same Stack. It says only "what it is
  stacked on can't merge" or "a pull request above it can't merge".
- Activity names the queue's branch only to people who can see that branch, also after it is deleted. To others the
  merge box and the lists don't show the queue.
- To others, an entry is **A private pull request** with its place, and nothing else. The API says the same.
- In a Stack, a pull request below a private one shows only **In the merge queue**, without its place.
- Adding asks about [publishing](./pr-merge.md#private-commits) when the merge would do that. The entry leaves when
  other people would see the commits by the time it lands.
- **Make private** takes the branch's pull requests out of their queue first, and gives no reason.

## Where it shows

- **The merge box**: how many are ahead, then the place, the checks and **Remove from queue**.
- **The queue page**, `/{owner}/{repo}/queue?branch=main`: every entry in order, with its checks and its reason to wait.
  The button **Merge queue** on the pull request list opens it. So do the merge box and the rule in Settings.
- **Lists of pull requests**: a badge such as "Queued · 3rd".
- **Activity**: a line for joining and for leaving.
- **Actions**: the trigger filter has **Merge queue**.

The API routes are in the [API reference](./api-reference.md#merge-queue), and [`cz pr merge`](./cli.md) adds to the
queue. Webhooks get `pull_request` with [`enqueued` and `dequeued`](./webhooks.md#pull_request-merge-queue-actions).

## How it works

`MergeQueueService` (`internal/service/merge_queue_*.go`) is one worker in each server process. It looks at each queue
with entries every 10 seconds, and at once after a push, a check, a review or a change to the queue.

- **One worker for each queue.** A Postgres advisory lock lets a single process work on a queue. A crash releases it.
- **Wakes are merged.** However many come while a repository's queues are being looked at, they cause one more look. A
  look stops after 10 minutes, and the next one goes on from what it saved.
- **A restart loses nothing.** An entry is marked `landing` before the branch moves. After a crash the next look asks
  whether the branch holds the queue commit. If so, it does the rest of the merge. If not, it starts the landing again.
- **Every move of the branch is a compare-and-swap**, so a push or a bypassing merge in between only causes a new build.
- **One merge path.** `MergeService` judges and finishes direct merges, auto-merges and landings alike.

Migration `225` adds `merge_queues`, `merge_queue_entries` and `merge_queue_entry_pulls`, and the three columns on
`branch_protections`. A pull request is in one entry at most. [Deleting](./deleting.md) one removes its entry first.

## Not supported

- A webhook that asks external CI to test a queue commit
- Testing several pull requests in one Run
- Jumping the queue, changing its order and pausing it
- Fast-forward merges through a queue
- One list of the queues of an organization or a person
