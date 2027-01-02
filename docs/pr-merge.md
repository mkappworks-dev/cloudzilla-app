# Pull Request Merge Strategies

Cloudzilla supports four merge strategies, which you select on the PR detail page. A repository can turn each one off
([Allowed methods](#allowed-methods)).

**Diff view:** The PR's Files tab (`PagePullFiles`) diffs head's tip against its merge base with base, like
`git diff base...head`. Commits that land on base after head branched off therefore don't show up as reverted by the PR.
Branches with no common history fall back to a diff between the two tips. The Files badge, CODEOWNERS reviewer
auto-request and suggested reviewers use the same file list.

**Merged PRs:** once head is merged into base, both the commit range and the diff between the branches are empty. A
merge therefore records the base tip it saw and the head tip it merged. These are `pull_requests.merged_base_sha` and
`merged_head_sha` (migration 120), set by `PullService.RecordMergedRange` after `SetState`. The Commits tab, Files tab
and their badges read from those two SHAs instead of the branches (`pullDiffRefs`).

At startup, `PullService.BackfillMergedRanges` (`CodeService.ReconstructMergedRange`) rebuilds a PR merged earlier:

- **Merge commit:** when its second parent is the head tip, its first parent is the base tip.
- **Fast-forward:** it counts the recorded number of commits down from the head.
- **Can't be rebuilt:** a squash merge, a deleted or moved head branch, or a missing commit count. The PR keeps empty
  SHAs, and its Commits and Files tabs say "unavailable after merge" instead of "No changes."

## Available Strategies

| Strategy        | Button                | When shown                           | What it does                                            |
| --------------- | --------------------- | ------------------------------------ | ------------------------------------------------------- |
| Fast-forward    | "Fast-forward"        | Head is a direct descendant of base  | Advances base branch ref — no new commit                |
| Three-way merge | "Create merge commit" | FF or clean three-way merge possible | Creates a commit with two parents (base + head)         |
| Squash merge    | "Squash and merge"    | FF or clean three-way merge possible | Collapses head commits into a single new commit on base |
| Rebase merge    | "Rebase and merge"    | FF or clean three-way merge possible | Replays each head commit onto base, keeping authors     |

**Rebase merge** (`CodeService.RebaseMergePullRequest`) lists the commits head has over base with `commitRange`, oldest
first. It replays each onto base's tip with the same in-memory three-way merge as conflict detection
(`mergeTreesNoConflict`), with the commit's own parent as the merge base.

- **Signing:** each replayed commit keeps its author, author date and message. Its committer is the instance, which
  signs it like a squash commit. Under `require_signed_commits`, a rebase therefore needs an instance signing key and
  treats the PR's own commits like a squash does.
- **Moving base:** `gitref.Move` then fast-forwards base to the last commit. The pinned head (`ErrRefMoved`) and a push
  to base during the merge therefore fail as for the other strategies.
- **Conflict:** a conflict in any commit answers `422` ("conflicting changes in both branches") and moves no ref.
- **Merge commits:** a merge commit anywhere in the range answers `422` (`ErrRebaseMergeCommit`). Replaying it onto a
  linear history is out of scope, so use a merge commit or a squash.

The merge box offers Rebase whenever the PR has no whole-branch conflict. Two cases are therefore refused only when
someone attempts the rebase: a conflict in a later replayed commit, and a merge commit in the range.

**Conflict detection:** `mergeFiles` performs a pure tree-level three-way merge in memory. A path (a file, symlink or
submodule pointer) conflicts when both sides changed it relative to the merge base, in content or in mode. The page then
hides all merge buttons and shows a conflict warning. That includes a chmod on one side and an edit on the other, which
`git merge` would combine. The developer must rebase locally and push. The Files tab marks each conflicting path in its
file list and file header. Only the merge methods write the merged tree, through `mergeTreesNoConflict`. Viewing a PR
writes nothing to the repo.

As in `git merge`, it is also a conflict when one side has a file, symlink or submodule and the other has a directory at
the same path. For example, base adds the file `lib` and head adds `lib/x`. No path changed on both sides, but a tree
can't hold two entries named `lib`.

**History walks:** Viewing and merging a PR read only the history since base and head diverged, not all of either
branch. `findMergeBase` and `isAncestor` (`merge_base.go`) are git's merge-base walk, exact under any clock skew. The
Ahead/Behind counts and the Commits tab come from `commitRange`, which lists what `git rev-list a..b` does, in its
order. Under clock skew deeper than its slop, that can include commits base reaches. History made within one second, as
scripts make it, can still be read to the root.

## Allowed methods

`repositories` has `allow_fast_forward`, `allow_merge_commit`, `allow_squash_merge` and `allow_rebase_merge` (migration
160, all default true), edited in the settings page's **Pull requests** section (`POST /{owner}/{repo}/settings/pulls`,
admins and owners). Saving with every method off answers `422` and changes nothing. `RepoService.PullSettings` reads
them; `model.PullSettings.AllowsStrategy` maps a strategy name to its flag, with any unknown name counting as a
fast-forward.

- **The merge box** offers only the allowed methods that fit the PR. It preselects the first allowed one in the order
  squash, merge commit, rebase, fast-forward. When the PR is ready but the repository allows none of its fitting
  methods, the box says so instead of showing a button.
- **The server refuses a disallowed method** with `422` ("this repository does not allow squash merges"). This holds on
  the PR page, the JSON API, the CLI and auto-merge: `mergePull` checks first, and enabling auto-merge checks the method
  too.
- **Saving the settings disarms auto-merge** on every open PR armed with a method that is no longer allowed. None is
  then left to fire and be refused. Re-enable it with an allowed method.
- **Each disarm is recorded**, like turning auto-merge off by hand, as an `auto_merge_disabled` timeline event by the
  acting user. Its detail is `method_disallowed`, `user`, `stacked` ([stacked-prs](./stacked-prs.md#auto-merge)),
  `new_commits` or `upgraded` ([auto-merge from a fork](#auto-merge-from-a-fork)). A disarm by a settings change also
  sends an `auto_merge_disabled` notification to the user who armed it, unless they made the change themselves. When the
  system disarms auto-merge because the arming user lost write access, it leaves no event.

These options and the branch rules can be copied to another repository with a [settings file](./settings-file.md).

## Deleting the head branch

Every merged or closed PR shows one state card (`components.PullStateCard`) on Overview where the merge box was. Readers
see the text and the link.

- **Merged** links the commit the merge left on base (`merged_commit_sha`, read from base's tip right after the merge).
  A PR merged before migration 164 shows no link.
- **Closed** offers **Reopen pull request** to writers.

On a merged PR whose head is a branch of its own repository, the card also offers writers one of two buttons. A fork PR
has neither, because its head is in another repository.

- **Delete branch** shows while the branch exists.
- **Restore branch** shows once the branch is gone and the merged head commit is known (`merged_head_sha`). A PR merged
  before migration 120 therefore has no restore.

`DELETE` and `POST` `.../pulls/{n}/head-branch` do the work (`Handler.deletePullHead`). Deleting refuses with `422`, and
the button is hidden, for:

- the default or base branch
- a read-only repository
- a branch a protection rule would refuse to delete (`BranchProtection.CheckDelete`, for the acting user)
- a branch another open PR, in this repository or a fork, uses as its head

The deletion is a compare-and-swap (`DeleteBranchAt`), so a push since the page loaded answers `409` and keeps its
commits. Restoring runs `CheckCreate` for the acting user and recreates the branch at `merged_head_sha`.

Both actions record a `head_deleted` / `head_restored` timeline event (detail: the branch name) and fire the `create`
and `delete` webhooks as the Branches page does (`dispatchRefEvent`).

**Automatic deletion.** With `repositories.delete_branch_on_merge` on, `mergePull` deletes the head branch after a
successful merge, as the merging user and under the same checks. It deletes the branch only at the head commit the merge
took, so commits pushed meanwhile keep the branch. If something refuses the deletion (protection, another open PR on the
branch, a fork head), the server logs it and the merge still succeeds.

## Stacks

A pull request in a Stack merges together with every member below it, or not at all: `mergePull` hands it to
`mergeStack`. See [stacked-prs](./stacked-prs.md).

## Private commits

Merging a [private branch](./private-branches.md) into one more people can see makes its commits visible there.
`CodeService.land` decides whether a merge does that, under the repository's ref lock, right before the base moves. It
checks which invite lists the new commits belong to, so the check holds for every method, Stacks and auto-merge. Without
the merger's consent it returns `ErrPublishUnconfirmed`, and the handler answers `409`.

- **The confirm dialog** adds a note with the commits people will see, and a checkbox that sends `publish_private=true`.
- **Enabling auto-merge** opens the same dialog, only when the merge would publish.
  `pull_requests.auto_merge_publish_to` stores the answer with the audience it was given for: the base's invite list, or
  0 for everybody. The merge reads it again under the ref lock, and is refused when the base has another audience by
  then.
- **What becomes visible:** `ff`, `rebase` and `merge` publish the commits themselves, `squash` only their combined
  changes and the message.
- **The pull request stays private** after the merge. A manager of its list can reveal it with
  `POST .../pulls/{n}/reveal`, once it is merged or closed.
- **Update branch, conflict resolution and restacks never publish:** the server refuses them when they would bring
  private commits onto a branch more people can see.

The audit log records publishing merges as `private_branch.merge` and reveals as `pull.reveal`.

## Merge queue

A branch rule can give a branch a [merge queue](./merge-queue.md). Pull requests then join the queue, and the server
merges them one after another. `PATCH .../pulls/{number}` with `state=merged` answers `422` and names the queue route. A
merge past the queue needs `allow_admin_bypass`.

The merge box then offers **Add to merge queue** and **Add to queue when ready**. Two more states come before all
others:

| State          | When                                                   | Footer                        |
| -------------- | ------------------------------------------------------ | ----------------------------- |
| In the queue   | the pull request is in an entry                        | Remove from queue, View queue |
| A check failed | it is, and a required check failed on its queue commit | the same                      |

## Merge Flow

The merge box offers the strategies `CodeService.Mergeability` allows. A click sends
`PATCH /api/v1/repos/{owner}/{repo}/pulls/{number}` with `state=merged` and `merge_strategy=ff|merge|squash|rebase`.
`MergeService` (`internal/service/merge_service.go`) then does this:

1. Runs the checks and the merge.
2. Records the `merged` timeline event.
3. Sends the `pull_request` webhook, the notification and the activity event.
4. [Closes issues](#closing-issues).

HTMX callers get `204`.

A conflict, a missing branch or a [tree too large](./code-browser.md#large-trees) to merge is `422`. The answer is
`409`, and the PR stays open, in two cases: a push moved the base branch during the merge, or the head branch isn't at
the expected commit any more (see below).

**HTMX responses:** `UpdatePull` (merge, close, reopen, draft toggle, auto-merge) and `SubmitReview` answer an HTMX
request with `204 No Content`. The page's `hx-on::after:request` stores a toast in `sessionStorage` and reloads. The
server therefore renders every box, badge and the timeline fresh. A partial could go stale.

**Concurrent pushes:** every server-side commit (merges, applied suggestions, web file commits, wiki edits) advances its
branch through `gitref.Move`, a compare-and-swap against the tip it read. If a push moved the branch in between,
`gitref.Move` refuses the update with `ErrRefMoved`. Handlers answer 409 ("branch was updated while saving; reload and
try again"), and the pushed commits stay. An unconditional write would be a force push that skips the `block_force_push`
check, which only runs in receive-pack.

The head branch gets the same guard. `UpdatePull` and `tryAutoMerge` resolve head to a commit and check that commit's
required statuses with `BranchProtection.CheckMerge`. They then pass its hash to the merge method. If a push moved head
since, the merge fails instead of merging commits the required checks never saw. The head is read again right before the
base branch moves. `UpdatePull` then answers 409 (`ErrHeadMoved`), and auto-merge leaves the PR open.

**The commits that the page shows:** the page merges, or adds to the [merge queue](./merge-queue.md), only the commits
that it showed (`SeenHeads`).

- The merge button and the queue button send the head commit as `head_sha`. For a Stack they also send the heads of the
  pull requests below, lowest first, as `stack_head_shas`.
- When one of them has moved, or other pull requests would merge, the answer is `409` and nothing merges or joins the
  queue. The message asks the person to reload the page, which then shows the new commits.
- The page reads each branch once (`RefView.Pinned`). A push while it loads can't put other commits under the button
  than the page shows.
- This holds for every method, and for an administrator who merges past a rule or the merge queue.
- When a restack is refused or not needed any more, only the merge box is replaced. Its buttons then name no commit. So
  a merge, the queue and auto-merge for a pull request from a fork need a reload first.
- A page request without `head_sha` is refused the same way. In the API both fields are optional.

**One merge path:** `UpdatePull`, `tryAutoMerge` and the [merge queue](./merge-queue.md) all go through `MergeService`.
Every merge, manual or automatic, therefore gets the same checks and side effects. Auto-merge acts as the user who armed
it (`pull_requests.auto_merge_by`, set by `EnableAutoMerge`). The git author of its merge and squash commits is
`auto-merge <auto-merge@localhost>`. `tryAutoMerge` disarms auto-merge instead of merging in four cases:

- No arming user is recorded, because it was armed before migration 102 or the user was deleted.
- The arming user can no longer write the repo.
- Its head, or that of a Stack member below it, isn't a [branch name](#head-and-base), as an older version allowed.
  Turning auto-merge on for such a head is refused too. People can still merge these pull requests.
- It is armed with fast-forward, and the base branch has got a [merge queue](./merge-queue.md).

#### Auto-merge from a fork

On a pull request from a fork, auto-merge merges only the commit that somebody turned it on for
(`pull_requests.auto_merge_head_sha`, migration 226). A push to the head branch then does one of two things:

| Who pushed                                                                                     | Auto-merge                                                       |
| ---------------------------------------------------------------------------------------------- | ---------------------------------------------------------------- |
| Somebody who can write to the base, also through [edits by maintainers](#edits-by-maintainers) | Stays on, for the new commit                                     |
| Anybody else, also the pull request's author, a deploy key or a Workflow token                 | Turns off. Whoever turned it on gets a notification and an email |

- **Update branch** and applied suggestions count as a push by the person who clicks.
- A writer's push keeps it on only when it follows the commit that auto-merge was on for. It doesn't approve commits
  that somebody else pushed in between.
- Two pushes within seconds of each other can also turn it off, when the server handles the second one first.
- Commits that were pushed while the pull request was closed turn it off when the pull request opens again.
- The page sends the head commit that it shows as `head_sha`. When the head has moved since, the answer is `409`.
- An API client has to send `head_sha` too. Without it the answer is `422`, and `409` for a request from the page.
- On a branch with a [merge queue](./merge-queue.md) the same commit joins the queue, and no other.
- The upgrade to v0.15.0 turns off auto-merge on pull requests from a fork, because no earlier version stored the
  commit. Whoever turned it on gets a notification.

Pull requests inside one repository keep auto-merge on after a push, because only its writers can push there. This
includes Stacks.

#### After a failed Run

Auto-merge still tries when the base branch's rule has required checks, because these decide. So an optional Job that
fails doesn't stop it. Without required checks a failed Run leaves the pull request open. Auto-merge never uses an admin
bypass, whoever armed it.

**Tree order:** those commits write their trees through `writeTree`, which sorts entries the way git does. A directory
compares as its name plus `/`, so `docs.md` comes before `docs/`. go-git refuses to encode a tree in any other order
("entries in tree are not sorted").

## Head and base

The head and the base of a pull request must be branches, named by their short names. The head is a branch of the head
repository. `PullService` checks both for the page, the API, `cz`, Stacks, reverts and cherry-picks.

- A commit SHA, a tag or a full name such as `refs/heads/main` is refused with `422`. So is a branch whose own name
  starts with a 40-character SHA or `refs/`.
- A [private branch](./private-branches.md) that the author can't see gets the same answer as a missing one.
- Reopening a pull request moves its head to the branch's current commit.

## Pull requests from a fork

A pull request can take its head branch from any repository of the base's fork network. That is the base itself, a fork
of it, a fork of a fork, a sibling fork, or the source it was forked from. Two repositories are in one network when
following `fork_of_id` from each reaches the same root. `pull_requests.head_repo_id` names the head repository
(migration 141), and is NULL once that repository is hard-deleted. `head_repo_label` keeps a copy of its `owner/name`.

- **Opening.** `PullService.CreateFromHead` needs `CanRead` on the base and `CanWrite` on the head repository, and the
  head branch must exist there. A repository outside the network is `422`, a head the author can't write is `403`. The
  base can limit who opens one ([contributions](./contributions.md)).
- **The head is copied into the base.** `CodeService.CopyPullHead` copies the head commit and every object the base
  lacks into the base's object store. It is pure go-git and uses `revlist` against the base's branch tips.
  `refs/pull/<n>/head` in the base points at the head commit. `PullRequest.HeadRef()` is that ref for a fork pull
  request and the branch name for any other. The merge strategies, `Mergeability`, the commit list and the diff above
  therefore run on one repository, unchanged. `resolveRef` accepts a `refs/pull/` name as a whole.
- **Merging writes only the base.** A merge never changes the fork's refs. It records `merged_base_sha` and
  `merged_head_sha` as usual, and the commits are in the base. The tabs of a merged fork pull request therefore survive
  the fork's deletion. A default merge message names the head as `owner/name:branch`, not the internal ref.
- **The base's writers can't change the fork** unless the pull request allows
  [edits by maintainers](#edits-by-maintainers). Without it, **Update branch**, **Resolve conflicts** and applying a
  suggestion answer `422`, and the merge box shows a note instead of the button.
- **Pushes to the fork** copy the new commit into each base and move the ref and `head_sha`
  ([git-transport](./git-transport.md#after-a-push)). A push to a base branch that shares a fork pull request's head
  branch name leaves it alone. Nothing moves while the author or the pusher is banned from the base
  ([bans](./contributions.md#bans)).
- **The head is deleted or moved.**
  - Soft-deleting the head repository, or deleting its branch, closes the open pull request. The `closed` timeline event
    ("head repository was deleted", "head branch was deleted") names the ghost user.
  - A hard delete (purge) sets `head_repo_id` to NULL and closes nothing. The pull request stays open and still merges,
    because the base holds the objects.
  - A rename or transfer changes nothing, because the row stores the id. The page reads the current name.
- **Private heads.** A reader of the base who can't read the head repository still sees the pull request, its diff and
  its commits. The page shows the head as "a fork". The JSON has `head_repo_hidden: true` and no `head_repo`. While the
  pull request allows edits by maintainers, people who can write to the base see the name.
- **Imported pull requests** whose head branch isn't in the repository use the same state. `head_repo_id` is NULL and
  `head_repo_label` is the source's name. `refs/pull/<n>/head` came with the [import](./repo-import.md#pull-requests).
- **Not offered:** pull requests between repositories outside one network.

### Edits by maintainers

**Allow edits by maintainers** is a switch on an open pull request from a fork. While it is on, people who can write to
the base can also commit to the head branch. `HeadGrantService` (`internal/service/head_grant_service.go`) decides.

**The switch**

- It is a checkbox on the New pull request form and a row in the pull request's sidebar. It is off by default.
- Only somebody who can manage the fork can turn it on. Being the author isn't enough, and neither is admin mode.
- The author and people who can manage the fork can turn it off.
- Base writers see whether it is on. Other readers see neither the switch nor its timeline events.
- A pull request from the fork's default branch can't have it.
- Closing or merging the pull request turns it off, and reopening doesn't turn it back on. A transfer of the base or the
  fork turns it off too.
- `pull_requests.maintainer_edits_by` (migration 224) is the person who turned it on. The access stops while that person
  is suspended or can't manage the fork, and returns when they can again. The author and the fork's managers can still
  turn the switch off meanwhile.

**Who gets in**

All of this must be true when the commit lands:

- The person can write to the base by role. Admin mode, deploy keys and Workflow tokens don't count.
- The person can see the pull request.
- Neither the person nor the pull request's author is [banned](./contributions.md#bans) from the base, and the person
  isn't banned from the fork.
- Neither repository is deleted, archived or a pull mirror.
- The branch exists and isn't [private](./private-branches.md).
- No other open pull request from the branch has auto-merge on, and none is in a [Stack](./stacked-prs.md) inside the
  fork. Otherwise a commit could reach another branch of the fork without its owner.

**What they can do**

| Action                                                  | Allowed                                                                     |
| ------------------------------------------------------- | --------------------------------------------------------------------------- |
| `git push` to the head branch, over HTTP and SSH        | Yes, also by force                                                          |
| Push any other branch or a tag, delete the branch       | No                                                                          |
| Apply suggestions, **Update branch**, resolve conflicts | Yes                                                                         |
| Change files in the browser                             | Yes, on the head branch only, and only when they can read the fork          |
| Upload [Git LFS](./git-lfs.md) files                    | No. A commit may point only to LFS files that the fork has                  |
| Change Workflow or action files                         | Only to what they are on the base branch ([ci](./ci.md#fork-pull-requests)) |

- The fork's own branch rules and [push rules](./repo-rules.md) apply, and nobody gets a bypass from the base.
- New objects count against the fork owner's storage.
- The audit log of the fork records each change as `pull.maintainer_push`, with the old and the new commit. An owner can
  find a commit there that a force push removed. `pull.maintainer_edits.enable` and `.disable` record the switch.

**Commits of the base**

**Update branch** and **Resolve conflicts** copy commits of the base branch into the fork. Both answer `422` in these
cases:

- The base branch is private.
- The base is private and the fork is public.
- The base is private and the pull request's author can't read it.

Other readers of a private fork aren't checked. They can read the copied commits there, as after **Sync fork**. The copy
doesn't bring Git LFS files.

**Private forks**

- Git shows a maintainer who can't read the fork only the branches that they can push to, and `HEAD` points to one of
  them. See [private-branches](./private-branches.md#refview).
- The fork's pages, its API and its LFS downloads stay `404` for them.

## Syncing a fork with its parent

A fork's home page (`PageRepo`) shows a strip under the header: "This branch is N commits ahead of, M behind
`owner/name:branch`". It compares the fork's default branch with the parent's default branch. It appears only when all
of these are true:

- The parent exists.
- The viewer can read the parent.
- The two branches share history.

Counts come from `CodeService.ForkDivergence`, which uses the merge-base and `commitRange` walks of "History walks"
above. They run on the fork's object store with the parent's as a read-only fallback, so viewing copies nothing. A count
of 1000 or more shows as "1000+".

A viewer with write access sees **Sync fork** while the fork is behind. It posts a CSRF-protected form to
`POST /{owner}/{repo}/sync-fork`. With HTMX, `hx-post` sends it and stores the "Synced" toast for the reload. A plain
POST redirects back to the fork. `CodeService.SyncFork` then:

- fast-forwards the fork's branch to the parent's tip when the fork has no commits of its own;
- otherwise writes a merge commit (parents: fork tip, parent tip), with the viewer as author. It is signed like other
  server-made commits and uses the same three-way merge as a PR;
- refuses with `422` on a conflict, and with `409` when the fork is not behind or the branch moved during the sync. A
  refusal changes no ref.

`copyObjects`, shared with `CopyPullHead`, copies the parent's objects into the fork only once the sync can go ahead.

When the fork has commits of its own, the strip also links **Compare**. That is the [compare page](#the-compare-page)
with the parent's default branch as base and the fork's as head. The New pull request page also links the compare page
for the branches picked ("Compare without opening a pull request").

The handler first runs the content-writable check and the storage quota check. Before the branch moves, `pushCheck`
judges the sync as a push of its result:

- `BranchProtection.CheckPushCommand` applies the branch rules.
- The [push rules](./repo-rules.md) apply.
- The secret scan only files alerts, because the secrets are in the parent already.

After the sync the handler runs `PushService.AfterScannedCommit`, so webhooks, pull request head updates and CI fire as
for any web commit. Only the default branch is synced.

### Commit author

`UpdatePull` gets the `GitAuthor` from `UserService.CommitAuthor`, which honours the merger's keep-email-private setting
(see [api-reference](./api-reference.md#commit-email-privacy)).

## The PR page's merge box

**Overview** (`/pulls/{n}`) shows the description, folded past a fixed height, then the merge box, then
[Activity](#activity). **Conversation** (`/pulls/{n}/conversation`) holds the [conversations](#the-conversation-tab).
Both pages have the [sidebar](#the-sidebar), and `pagePull` serves both.

Add comment, at the end of the tab row on every tab, opens the only new-comment box
(`fragments/pull_comment_box.templ`). Without JavaScript it links to a plain form on Conversation. Links to a comment
point at Conversation. Overview forwards an old `#comment-N` link with a script, because a fragment never reaches the
server.

`MergeabilityBox` (`components/mergeability_box.templ`) picks one state, first match wins:

| State                 | When                                                   | Footer             |
| --------------------- | ------------------------------------------------------ | ------------------ |
| Draft                 | the PR is a draft                                      | Ready for review   |
| Conflicts             | head and base changed the same path                    | Close only         |
| Up to date            | head has nothing base lacks                            | Close only         |
| Changes requested     | a reviewer's standing verdict is `changes_requested`   | Close only         |
| Blocked by push rules | a push rule refuses what the merge brings in           | disabled Merge     |
| Checks failing        | a required check failed or errored with none passing   | disabled Merge     |
| Review required       | approvals are below the branch protection rule's count | Enable auto-merge  |
| Waiting on checks     | a required check has not reported success yet          | Enable auto-merge  |
| Ready                 | otherwise                                              | Merge split button |
| Waiting               | Ready, for a viewer without write access               | none (lock line)   |

The box offers auto-merge only in "Review required" and "Waiting on checks", because failing required checks need a push
or a re-run first. Its button is outlined, since only merging is green. With no branch protection rule there are no
required reviews or checks, so the box goes from Ready straight to Merge.

Once auto-merge is armed (`boxStateOf`), the header depends on what the pull request needs. Both cases offer Disable:

- **It only has to wait:** every viewer sees a neutral header that says "Will merge after 1 more approval". It also
  names the strategy and who turned auto-merge on.
- **It needs a person first** (conflicts, a restack, requested changes, failing checks): it keeps its own header, and
  the footer says that auto-merge is on. The same holds when the armed strategy no longer fits.

**Colours.** Merging is the only green button. Ready for review is the solid black or white one on a clean draft and
outlined while the draft has something to fix. A merged pull request is purple, an Outdated thread grey, and a file that
changed since you viewed it blue.

**Ready title.** A green box says "Ready to merge" alone only when nothing is left to note. When the PR is behind the
base branch, or has unresolved threads that no rule blocks on, the title names what remains: "Ready to merge, 2 behind
the base branch". That box keeps its green icon and Merge button, since nothing blocks. Its header turns neutral, so
that readers don't overlook the rest of the title under a success colour.

**Check rows.** Checks that ran without being required get a row of their own (`MergeabilityBoxData.OtherChecks`), so a
box always mentions CI that ran.

**Status line.** Every PR tab shows one line under "wants to merge" (`components.PullStatus`): the Stack button, the CI
status, then **Blocked**. The header therefore has the same height on every tab. When only one of the three is there, it
joins the line above. Blocked names the only blocker and links to it. With several, it reads "Blocked: Conflicts with
main +2" and opens the list. Both buttons are `<details>`, so they open without JavaScript. Resolving, reopening, adding
or deleting a published code conversation sends the line again (`PullStatusPartial`), since a rule can block on
unresolved ones.

`Handler.loadMergeInputs` reads everything the merge box depends on (draft, `Mergeability`, standing requests for
changes, required review and check counts) into a `MergeabilityBoxData`. Overview and Conversation render the header
from it. The Commits, Checks and Files tabs call `loadMergeInputs` through `pullBlockers`. `components.MergeBlockers`
maps those inputs to a list whose first item is always the box's state. The header then drops Draft, which the badge
beside it already says, and moves what must be fixed (red) before what only waits (plain):

| Blocker           | Label                                                        | Fix or wait | Links to                     |
| ----------------- | ------------------------------------------------------------ | ----------- | ---------------------------- |
| Needs restack     | "Needs restack"                                              | fix         | the merge box (`#merge-box`) |
| Conflicts         | "Conflicts with main"                                        | fix         | the merge box                |
| Changes requested | "ada requested changes" (two names, then "ada and 2 others") | fix         | the merge box                |
| Failing checks    | "2 failing checks"                                           | fix         | the Checks tab               |
| Review required   | "1 of 2 approvals"                                           | wait        | the merge box                |
| Waiting on checks | "Waiting on 2 checks" (not yet run)                          | wait        | the Checks tab               |
| A protection rule | its own label, see "Rules beyond reviews and checks"         | wait        | the merge box                |
| A member below    | "#340 below can't merge"                                     | wait        | the merge box                |

No blocker shows for a pull request that is up to date, ready, merged or closed. None shows either when `Mergeability`
failed and nothing else blocks. When `Mergeability` failed, the box shows "unavailable", while the header still names
the non-git blockers. The blockers are the same for every viewer who can read the pull request.
`CodeService.Mergeability` is memoized per (repository, base tip, head tip). The extra tabs therefore pay for the merge
check once per push, not once per page load.

**Tabs.** The tab row sticks to the top of the screen. `html:has([data-pull-tabs])` in `tailwind/input.css` sets the
scroll padding that keeps a linked thread, comment or file below it. Anything else that sticks starts at `top-16`.

**Viewers without write access** see "Ready, waiting for a maintainer" in a neutral header where a writer sees "Ready to
merge". A lock line replaces the buttons. Their other states read the same, since those say what blocks the merge.

**Conflicts:** the box lists three conflicting paths, each linked to its file on the Files tab, and folds the rest
behind "Show N more files". The paths (`Mergeability.ConflictPaths`) come from the same in-memory merge as the check, so
there is no second merge. Under them, "Resolve on your machine" unfolds two things: the commands for merging base into
head locally (`git fetch`, `git switch`, `git merge`, `git push`) and a Check again button. It starts open for a viewer
who has no **Resolve conflicts** button. A draft with conflicts shows the same paths and steps beneath a "Draft with
merge conflicts" header. Its footer puts the conflict note before Ready for review.

A writer sees **Resolve conflicts** on an open pull request whose conflicts the page can express
(`MergeabilityBoxData.CanResolveConflicts`, from `PullConflicts`, read only for writers). Otherwise `ResolveNote` says
why: the head is in a fork that they can't commit to, or the cause `PullConflicts.Unresolvable` names. See
[Resolving conflicts in the browser](#resolving-conflicts-in-the-browser).

**Empty comparison:** `PullService.CreateFromHead` returns `ErrPullNoChanges` when head has no commit base lacks. The
JSON API answers `422`, and the form re-renders with the compare page's sentence. On the new pull request form, a
compare summary with no commits disables Create pull request and Save as draft, and focuses the head selector. Picking
another branch enables them again and keeps the typed text.

**Head preselected on a new pull request:** without `?head=`, `CodeService.NewestBranchAhead` looks at the 20 newest
tips. It picks the branch with the newest tip commit that base does not contain. Git keeps no push time per branch, so
it uses the commit time instead. A branch with no history in common with the base, such as an orphan `gh-pages`, is
skipped. When none is ahead the picker starts on "Choose a branch" and submitting is off.

**Update branch:** a writer sees it beside Merge whenever head is behind base without conflicts
(`MergeabilityBoxData.CanUpdateBranch`). For a pull request from a fork, it needs
[edits by maintainers](#edits-by-maintainers) and runs `CodeService.UpdateForkPullBranch`.
`POST …/pulls/{n}/update-branch` calls `CodeService.UpdatePullBranch`, which merges base into head as a two-parent
commit by the caller (`Merge branch 'main' into 'feature'`, parents head then base). It goes through `gitref.Move`, so a
push that lands meanwhile gets `409`. A conflict gets `422` and leaves head alone. A head that already contains base
gets `409` (`ErrBranchUpToDate`). Like applied suggestions, the commit runs the push side effects
(`PushService.AfterWebCommit`) and needs `repo:write` on a token.

**Dismissing a review:** "Changes requested" lists each blocking reviewer, and a repo admin or owner (`CanManage`) gets
Dismiss review beside each. A writer doesn't, because writers can merge and would then clear the check on themselves.
The dialog requires a reason of at most 500 characters. An admin can only dismiss a standing request for changes, not an
approval.

`PullReviewService.Dismiss` turns a `changes_requested` review into `dismissed` (migration 121, with
`dismissed_by_name`, `dismissed_reason` and `dismissed_at`). Neither `HasChangesRequested` nor `CountApprovals` counts a
dismissed review, so the merge unblocks and auto-merge gets a turn. Activity keeps the request for changes and adds
"dismissed the review by …: reason". The audit log records the action as `pull.review.dismiss` (target the pull request,
metadata `review_id`, `reviewer`, `reason`). When the reviewer submits again, the new verdict replaces the dismissal.

**Imported verdicts:** the page shows a `pull_reviews` row with an `imported_author_id`, but the row never counts as an
approval or as requested changes. That stays true after its author [claimed](./repo-import.md#outside-authors) it. A
review the claimer submits here replaces the row and counts, unless the pull request is their own.

**The author's own verdicts:** `SubmitReview` refuses an Approve or Request changes from the pull request's author
(`ErrOwnPullVerdict`). For an imported pull request, that includes the account in `imported_authors.offered_to` or
`claimed_by` (`PullRequest.IsAuthor`). It holds while the ghost user still holds the row, and after a dismissal.

A verdict that account gave earlier never counts. The store's `reviewCounts` leaves it out of the approval count, the
code owner check, requested changes, a team request's "reviewed" and the review state on lists. The Reviewers card hides
it. Claiming the pull request turns the verdict into `dismissed`, unless the pull request is merged.

**Stale approvals:** a review records the head commit it was given on (`pull_reviews.commit_sha`, migration 152). That
is the `head_sha` the review dialog was rendered with, or the pull request's cached head when the request names none.

A branch protection rule with `ignore_stale_approvals` counts only approvals whose commit is the head the merge would
take. An author therefore can't collect approvals, push more code and merge: each reviewer approves the new head again.
`CheckMerge` compares against the head it resolves from git. If it can't resolve the head, it counts no approvals. The
merge box and the pull request list count the same way. The box's review row adds "1 approval predates the latest push
and no longer counts".

New rules turn it on: the create form ticks it, and the API defaults it to `true`. Rules from before migration 152 keep
counting every approval until an admin turns it on. A review from before the migration has no commit, so it never counts
under the flag. A `commented` review over a standing verdict keeps the verdict's commit.

**Rules beyond reviews and checks:** a branch protection rule can add four more checks, all in
`BranchProtectionService.CheckMerge`. It takes the merger (`MergeBy{UserID, Strategy}`), and auto-merge merges as the
user who armed it. Each check has its own sentinel error and its own merge-box blocker, shown in the box and in the
header. `BranchProtectionService.MergeBlocks` feeds both, so they can't disagree:

| Rule                        | Refuses while                                                                                    | Error                  | Blocker                                                      |
| --------------------------- | ------------------------------------------------------------------------------------------------ | ---------------------- | ------------------------------------------------------------ |
| merge allowlist             | the merger is not a listed user or a member of a listed team (no list: anyone with write access) | `ErrMergeNotAllowed`   | none; the merge is refused when attempted                    |
| `require_resolved_threads`  | a review thread with a published comment is unresolved                                           | `ErrUnresolvedThreads` | "N unresolved conversations"                                 |
| `require_signed_commits`    | a commit the pull request brings isn't `verified`, or a merge or squash can't be instance-signed | `ErrUnsignedCommit`    | "Commit abc1234 is not verified" / "No instance signing key" |
| `require_code_owner_review` | an owner of a changed file hasn't approved                                                       | `ErrCodeOwnerReview`   | "Needs code owner approval: @ada, @org/core"                 |

The server makes and signs a merge, squash or rebase commit. Under `require_signed_commits`, each therefore needs an
instance signing key (`security.secret_key` set, key readable). Without one, only a fast-forward merge passes, and the
blocker says so. The box asks about a fast-forward when one is possible, and about a merge commit otherwise.

The signed-commit and code-owner rules read the commits and the diff between the base and the head commit the merge was
checked at (`headSHA`). They never read the live head ref, and they fail closed when that commit can't be resolved. The
merge itself takes exactly that commit or fails with `ErrRefMoved`.

Code owners come from CODEOWNERS on the pull request's **base** branch, so the head can't rewrite its own reviewers.

- **Matching:** the last matching rule owns a path, and a rename counts both paths. A changed submodule counts by its
  path.
- **Approvals:** one approval from any owner of that rule is enough. Approvals count the way `CheckMerge` counts them
  for required reviews, so `ignore_stale_approvals` applies.
- **Owners:** an owner is a username (a [former one](./username-rename.md) counts while it redirects). It can also be
  `org/team` for a team of the repository's organization, and all the team's members count. The rule ignores an entry
  that names no one who exists, rather than locking the branch.
- **Patterns** follow the common CODEOWNERS forms. A pattern without a slash matches a name at any depth, and a leading
  slash anchors it. A trailing slash or `/**` covers a directory's tree, and a leading `**/` allows any depth.

With `allow_admin_bypass` on, a repository admin skips all of these and the review and status checks. The bypass is
recorded as in [git-transport](./git-transport.md#concurrent-ref-updates): only once the ordinary check has refused, and
in the audit log as `branch_protection.bypass`.

**Push rules** ([repo-rules](./repo-rules.md)): `mergePull` checks these too. It checks a fork's commits against whoever
merges, and it checks every squash title. The box shows the refusal as a blocker when no method on offer would pass.
Unlike the checks above, the rules judge auto-merge as nobody here, since its head can change after someone turned it
on. `mergePull` leaves a refused one open. Turning auto-merge on for a pull request it couldn't merge answers `422`.

**Push protection** scans the commits no branch or tag holds, after the push rules, and refuses a merge that adds a
blocked secret. See [secret-scanning](./secret-scanning.md#branches-and-tags-the-server-moves).

**Confirm step:** the Merge button opens a dialog showing the strategy and, for `merge` and `squash`, an editable commit
title and message. A merge commit defaults to `Merge branch 'head' into 'base'` (`service.DefaultMergeMessage`). A
squash defaults to `<PR title> (#n)`, with the PR's commit subjects, oldest first, as the body (`DefaultSquashMessage`,
capped at 100 subjects). A fast-forward shows no fields because it creates no commit. The dialog patches `merge_title`
and `merge_message`. Closing keywords in them close issues like those in commit messages. Enabling auto-merge patches at
once and keeps the default message.

**Merged header:** the merged event's `detail` holds the number of commits that merged. The server counts them before
the merge, since a fast-forward or merge commit leaves no range between base and head afterwards. The header names the
event's actor, not the author. A PR merged before the count was recorded falls back to its author and the commit count
of its recorded range. With neither, the header reads "merged into main" with no count.

**Reviewing:** the "Review changes" button and its dialog are part of `PullChrome`, so every tab has them. The dialog
posts to `/reviews`. Write access is required, and the PR author may only comment. A `commented` review never replaces
the reviewer's standing Approve or Request changes. Its summary becomes a comment beside them. See
[review summaries](#review-summaries).

**Review requests:** asking someone to review stores a `pull_reviews` row in state `requested`. Withdrawing the request
deletes only that row, and the reviewer's submitted review replaces it. A request to a team uses
`pull_review_requested_teams` instead, and any member's review answers it. See
[organizations](./organizations.md#repository-grants).

## Resolving conflicts in the browser

`CodeService.PullConflicts` lists what a writer would have to settle to merge base into head. Detection is the same
path-level check as above (`mergeFilesDetailed`): a path both branches changed is a conflict even when the edits don't
overlap. That is stricter than `git merge`. The resolver is line-level: `Merge3` merges a text file line by line, so
only overlapping regions become hunks. A file with none is `MergedAutomatically`, and so is one both sides changed
identically.

| Kind            | When                                                  | The writer chooses          |
| --------------- | ----------------------------------------------------- | --------------------------- |
| `text`          | both sides edited a text file                         | per hunk, or edits the file |
| `binary`        | both sides edited a file with a NUL in its first 8000 | one side's version          |
| `modify-delete` | one side edited the file, the other deleted it        | keep the file or delete it  |
| `mode`          | the sides differ in file mode                         | one side's mode and content |

`PullConflicts.Unresolvable` reports a conflict the page can't express, with its path and cause, and the merge box keeps
the command steps. The page can't express these conflicts:

- a file against a directory
- a symlink or submodule
- a text file over 1 MiB
- more than 50 conflicting files
- conflicting text files over 20 MiB or 500,000 lines together (all three versions)
- branches with no common history

Reading writes nothing to the repository.

- a file against a directory
- a symlink or submodule
- a text file over 1 MiB
- more than 50 conflicting files
- branches with no common history

Reading writes nothing to the repository.

`POST /api/v1/repos/{o}/{r}/pulls/{n}/resolve-conflicts` (`CodeService.ResolvePullConflicts`) commits the resolution. It
writes one merge commit on the head branch, with parents head then base, and the caller as author. The message is
`Merge branch 'main' into 'feature'` unless the caller sends one.

- **Content:** the files only head changed carry over. Each conflicting path takes its `head`, `base`, `delete` or
  `content` choice.
- **Check:** the server recomputes the conflict set at the `base_sha` and `head_sha` the caller read, and the set of
  paths must match it exactly. It answers `409` if either tip moved, and `422` otherwise.
- **Moving the head branch:** it goes through `gitref.Move`, so a push that lands meanwhile also gets `409`.
- **Rules:** it runs the branch protection check, the [push rules](./repo-rules.md), the push side effects and the
  writable checks of Update branch.

A draft may use it. A fork pull request may too while it allows [edits by maintainers](#edits-by-maintainers), and
answers `422` otherwise. Neither may one marked Needs restack, whose page
[replays its commits instead](./stacked-prs.md#resolving-a-restack-conflict-in-the-browser).

## Reverting and cherry-picking

A writer can undo a merged pull request or a commit, and copy a commit to another branch. Each makes one commit on a new
branch and opens a pull request with it. The target branch changes only when that pull request merges. **Revert** is on
the merged card of a pull request, and **Revert** and **Cherry-pick** are on the commit page. The
[API](./api-reference.md#revert-and-cherry-pick) has the same three actions.

**What is undone.** A pull request is undone in the branch it was merged into, whatever method merged it (`beforeMerge`
in `internal/service/code_service_apply.go`):

| The merge left                 | The revert goes back to                                            |
| ------------------------------ | ------------------------------------------------------------------ |
| a merge commit                 | its first parent                                                   |
| a squash commit                | its parent                                                         |
| the head itself (fast-forward) | the recorded base                                                  |
| copies of the commits (rebase) | the commit under the first copy, found by author, date and message |

The pull request must have its merged commit, head and base recorded. An older one offers no **Revert**; revert its
commit instead. A merge commit is always compared with its first parent. The first commit of a history can't be reverted
or picked.

**How it merges.** `ApplyChange` runs a three-way merge in memory, then line by line for files both sides changed, with
the limits of [resolving conflicts](#resolving-conflicts-in-the-browser). A conflict creates nothing. The answer names
the files, and the dialog adds the git commands for a clone. A change that the branch already has, or no longer has, is
refused too.

**The commit:**

| Kind        | Author             | Message                                                            |
| ----------- | ------------------ | ------------------------------------------------------------------ |
| Revert      | who reverts        | `Revert "<title>"` and what it reverts; a revert of one: `Reapply` |
| Cherry-pick | the original's own | the original's, then `(cherry picked from commit <sha>)`           |

**Checks.** The server checks the following before the branch exists. When the pull request can't be saved, it deletes
the branch again.

- Write access, a read-only repository, [who can contribute](./contributions.md) and the storage quota.
- Branch rules on the new name, [push rules](./repo-rules.md#every-server-side-path), push protection and Git LFS
  objects. A revert that brings back a secret or a protected path is refused.

The new branch sends the push events of a new branch, and the pull request sends `opened` without `synchronize`. The
target may move between the check and the new branch. The pull request is then behind its base, like any other.

**Trace.** Reverting a pull request adds a `reverted` line to its [Activity](#activity). Only people who can see the new
pull request see the line.

**Private commits.** See [private-branches](./private-branches.md#reverting-and-cherry-picking).

### Not supported

- Resolving the conflict in the browser.
- Picking several commits, or reverting a whole Stack, in one pull request.
- Reverting or picking into a fork.

## Wrapped diff lines

Wrap lines is on by default below `sm`, where the read-only tables (commits, wiki history, the edit preview) always
wrap. The rows after a line's first are indented past where its code starts, so only signs are in the sign column.
`.diff-code` cells hold the sign and the code, and `.diff-text` cells the code alone. The rules are in
`tailwind/input.css`.

`static/diff-wrap.js` adds what CSS can't. It keeps a sign and the indentation with the first token. It also offers
breaks after the punctuation inside long tokens, before any word is split. Call `window.czDiffWrap()` after making cells
wrap. htmx swaps don't need the call.

## Review threads

A line comment belongs to a review thread (`pull_review_threads`), and the thread owns the position: `path`, `diff_side`
and `line`. A new comment starts a thread, and a reply names it with `thread_id`. A second comment started on the same
line makes a second thread. The Files tab therefore groups comments by thread id, and lists several threads on one line
in creation order. Each thread's row carries the anchor `#thread-<id>`. Opening the page at that anchor scrolls to the
thread, highlights it and expands it if resolved.

A thread can cover several lines: `line` is the last one and `start_line` the first, with `0` for a single line. In the
Files tab, `static/diff-line-ranges.js` lets the user pick a range. They drag from a line's gutter, or Shift-click a
second line. Both ends must be on the same side of one hunk. The API checks only that `start_line` isn't after `line`
and that the range is at most 500 lines.

The server renders each thread and comment slot once, in the unified table. `static/diff-threads.js` moves those rows to
the split table and back when the layout changes. It matches a row's `data-line` to the diff row whose `data-lines`
names it. Ids therefore stay unique, and a draft survives the switch.

Comments and replies can be created only on an open pull request (`422` otherwise). Deleting a comment leaves its
replies, and deleting a thread's last comment deletes the thread in the same transaction.

`POST …/pulls/{n}/review_threads/{id}/resolve` resolves a thread, and `…/unresolve` reopens it. The thread's starter,
the pull request's author and writers may do either, in any pull request state. Anyone else gets `403`
(`Handler.mayResolve`, which [general comments](#resolving-a-general-comment) share).

**Reply and resolve** posts the reply with `resolve=true` and does both in one transaction, or neither. Such a reply is
never held in a pending review. When an account is deleted, `resolved_by_id` and `started_by_id` move to the ghost user
together with their name columns. A resolved thread renders as one line naming the resolver, with Show to expand it.

The toolbar says "N unresolved" while the pull request is open, which blocks merging only under
`require_resolved_threads`.

Opening `#thread-<id>` on the Files tab expands the thread. The top of the card shows its path and line, because the
scroll can move the file header off screen. Paths wrap between segments (`components.PathLine`) and are never cut.

A thread follows its line across pushes. `anchor_blob` is the blob its line number refers to: the head's file for a
right-side thread, the merge base's for a left-side one (`FileDiff.OldBlob`/`NewBlob` carry the same hashes).

When anyone loads the Files tab of an open pull request, `PullLineCommentService.Reanchor` compares each thread's
`anchor_blob` with the diff's current blob for its path:

- **A changed blob** re-anchors the line through a line diff (`ReanchorLines`) and writes `line` and `anchor_blob`. When
  the line was changed or removed, it sets `outdated_at` instead.
- **A range** moves whole. A change to any of its lines, or a line added between them, makes it Outdated.
- **A path no longer in the diff** makes its thread outdated.
- **A migrated thread with an empty anchor** takes the current blob without moving.

Each write is conditional on the `anchor_blob` it read, so a slower request can't undo a newer one. Outdated stays set
even if a later push restores the line. The server doesn't re-anchor threads on merged and closed pull requests.

An Outdated thread, and one whose line is in no hunk, renders collapsed above its file's first hunk. The Outdated one
has an "Outdated" pill. A thread on a file no longer in the diff renders above the first file. All of these threads
still take replies and can still be resolved.

Applying a suggestion, alone or in a batch, answers `409` in two cases: its thread is Outdated, or its `anchor_blob` is
not the head's current blob for the path. Reloading the Files tab re-anchors it.

### The Conversation tab

It lists every conversation, in any pull request state, under Unresolved or Resolved. General comments and review
summaries come first, then review threads. It leaves out pending replies and any thread that holds only pending
comments, for their author too.

Each conversation is a `<details>` (`fragments.Conversation`, `fragments.ThreadConversation`) that starts folded, so the
page reads without JavaScript. `static/conversations.js` opens the card a `#comment-<id>` or `#thread-<id>` link names,
and sorts both groups. After every swap it puts the card under its group and updates the counts.

A comment on code shows the commented line under up to three lines of context. `CodeService.ThreadSnippets` reads it
from the thread's `anchor_blob`, so an Outdated thread shows the line it was written about.

Every action answers with the card. The thread endpoints also serve the Files tab, so a card adds `?view=conversation`
to get itself and not a row of the diff. "Reopened" shows on the card that was just unresolved and is not stored.

The tab's count is the number of conversations, resolved ones included. `CommentStore.CountConversations` counts them in
one query for the other tabs, and must agree with `view.ConversationList.Counts`.

### New comments

A comment is new to a signed-in user when someone else published it after they last saw its conversation
(`pull_conversation_reads`, migration 182). If they never opened the conversation, their first visit to the pull request
(`pull_visits`) counts instead. Without a first visit, nothing is new.

An author's first visit is the pull request's creation. Authors of pull requests from before migration 182 got a visit
then, so the upgrade marked nothing as new. An edit keeps `created_at`, so an edited comment isn't new again. A review's
comments get their `created_at` when the review is submitted.

Two places hold this rule and must agree. `CountConversations` has it in SQL, as the one query behind the "N new" tag of
the other tabs. `model.ConversationReads.IsNew` has it in Go, and marks each card.

Both rows are written by a `POST` from the browser (`…/visit`, `…/comments/{id}/seen`, `…/review_threads/{id}/seen`),
never by a page load, so without JavaScript nothing is marked. `at` is the newest comment the page showed, so one
written meanwhile stays new. `static/conversation-seen.js` sends them when a card on Conversation opens, or when a
conversation on Files changed comes on screen.

### The sidebar

It opens with "What needs a look" (`needsALook`), which stays in view from `lg` up and outside the folded Details below
it. It shows what is unresolved. A writer who isn't the author then sees what changed since their review, and then their
pending comments. A reader gets the first row only, and an author adds only the pending one. `conversations.js` rewrites
the first row after an answer, so its wording must match `lookComments`.

The Stack, Reviewers (changes requested, waiting, approved, then the rest), the metadata groups and the buttons follow
as cards. Conversation keeps only the people and Unsubscribe. The label, assignee, milestone and subscription fragments
are shared with issues and discussions, which have no cards, so they pick their classes by kind.

### Changed since your review

`pull_reviews.reviewed_sha` (migration 181) is the head of the user's last submitted review. It is not `commit_sha`,
which stays with a standing verdict when its author comments later. `reviewed_base_sha` (migration 183) is where the
pull request's diff started at that commit. A Stack rewrites the base branch, so it can't be worked out later; a restack
moves both. A review from before the migration falls back to the merge base of the reviewed commit and the base branch.

`CodeService.ChangedSince` compares each file of the diff in the two trees by object id and mode:

- A push that puts the reviewed content back, or a restack that keeps it, changes nothing.
- A base branch merged into the head counts when it changed a file of the diff.
- A file that was in the reviewed diff and is no longer in it counts too (`Dropped`), unless its changes landed on the
  base.

The paths come from the diff the tab already reads (`PullFiles`, or the files on Files changed).

The result (`view.SinceReview`) feeds four places:

- the "N changed" tag on Files changed, where it replaces the total
- the sidebar row
- the filter in the side panel
- "Since your review" in the [changes menu](#which-changes-show)

A review may have no commit recorded, or a force push and a clean-up may have removed its commit. The page then says
"The branch changed since your review" with no count and no filter.

The filter's views are links the server renders: `/files?show=changed` is "Only new changes" and `?show=files` is "Whole
files". Both show the whole diff to someone with nothing to compare. "Only new changes" is `CodeService.DiffSince`. It
merges the base's changes into the file as reviewed with `textmerge`, then compares the result with the head. The base's
lines are therefore left out. Each `FileDiff.Since` says what the file's note must explain:

| `Since.Base` | Meaning                                                                                      |
| ------------ | -------------------------------------------------------------------------------------------- |
| `hidden`     | The base also changed the file; its changes are left out                                     |
| `only`       | Only the base changed the file                                                               |
| `mixed`      | Both changed the same lines, or the file can't be merged by line, so it shows its whole diff |

The right side is always the head's blob, so comments on added and unchanged lines, expanders and Viewed marks work as
on the whole diff. The left side may exist in no commit, so a removed line takes no comment, except in a `mixed` file. A
dropped file takes no comments at all. Conversations on lines out of view become a count with a link to the whole file
(`view.ThreadsInSince`). A link to a file that isn't listed leaves the "Whole files" view for the whole diff.

### Which changes show

The menu above the diff offers all changes, those since your review, only one commit, and any range of commits. It is a
`<details>` with links and a plain `GET` form, so it works without JavaScript.

`/files?from=<sha>&to=<sha>` shows the commits after `from`, up to and including `to`. Without `from` it is the pull
request as it was at `to`; without `to` it runs to the latest commit. Both must be commits of the pull request
(`view.NewCommitRange`). One that isn't, as after a force push, shows all changes with a notice. A range wins over
`show`, and the panel's "since your review" filter is hidden in it.

`CodeService.RangeDiff` compares the pull request at `from` with the pull request at `to`, the way `DiffSince` does for
a review. It leaves out what a commit merged in from the base, and doesn't list a file only the base changed. A file
whose changes the range undid stays, with a note.

Conversations and Viewed marks are anchored to the latest commit. A range that stops before it (`CommitRange.Old`) has
no comments, comment buttons, Viewed boxes or conflict marks. "View file" opens the file at `to`, and its expanders send
`at=<to>`, which the expand endpoint checks against the pull request's commits.

### Activity

Overview ends with one line for each event, newest first, with "opened this pull request" last. `view.PullActivity`
merges `pull_events` with the comments, reviews, dismissals and resolved conversations, which have no event of their
own. It reads a resolve from `resolved_at`, so a conversation unresolved since has no line.

A comment shows its opening words and links to its card on Conversation, as do a review and a resolve. None of them is
rendered as Markdown. A review and the comments published with it share a timestamp. That is how one person's successive
reviews, which are one row in `pull_reviews`, get a line each.

A new event type needs its words in `pullEventVerb` or `stackEventEntry`. The page folds the list to six lines behind
"Show N older". Without JavaScript, every line shows.

### Comments and their replies

A comment that isn't on code is a `comments` row, and a reply is a row whose `parent_id` names the first comment.
Conversations are one level deep: `CommentService.ReplyForPull` stores a reply to a reply under the same first comment.
A reply is a comment in every other way, with the same notifications, email, webhook, mentions and activity event. Like
a comment, it can be posted on a closed or merged pull request. Only the pull request pages offer replies. An issue's
comments never have a parent.

Deleting a comment that has replies keeps its row with an empty `body` and `deleted_at` set, and drops its mentions and
reactions. The page then shows "This comment was deleted." above the replies. Deleting any other comment removes the
row. Deleting the last reply under a deleted comment removes both.

A deleted comment answers `404` to an edit or a second delete, but its conversation still takes replies. Only
`CommentStore.ListConversationsByPull` and `ListConversation` return deleted rows. The list counts, `sort:comments`, the
participants and the export skip them.

### Resolving a general comment

`POST …/pulls/{n}/comments/{id}/resolve` and `…/unresolve` resolve and reopen the conversation a comment or a review
summary starts. The same rule as for a thread applies: its first comment's author, the pull request's author and writers
may do it, in any pull request state. `resolved_by_id`, `resolved_by_name` and `resolved_at` are on the first comment,
so the ID of a reply answers `422`. A conversation whose first comment was deleted can still be resolved. `resolve=true`
with `parent_id` replies and resolves at once.

It is a note for readers only. The merge box, `require_resolved_threads` and the unresolved counts read review threads,
so an unresolved general comment never blocks a merge.

### Review summaries

`pull_reviews` holds one row per reviewer, which their next review overwrites. The merge box and the approval counts
need exactly that: the current verdict. A summary has to stay after it, because people reply to it.
`PullReviewStore.Submit` therefore stores a summary twice, in one transaction:

- in `pull_reviews.body`
- as a comment with `review_id` and `review_state`, the verdict as it was submitted (`changes_requested` still, after a
  dismissal)

A review without a summary adds no comment.

The Conversation tab reads summaries from `comments` only. A comment is the summary a review stands on while its
`created_at` equals the review's `submitted_at` (`sameSummary` in the store). [Activity](#activity) has a line for every
standing review, with or without one, and for every summary. Being comments, summaries also count in the pull request
list and `sort:comments`. The export writes a standing summary with the review and an overwritten one with the comments.

A summary takes replies and its author can edit it, which also updates `pull_reviews.body` when it is the standing one.
Deleting it answers `422`. Submitting sends the review's notification and webhook, and none for the comment. Mentions
count only in the summary of a Comment that left a standing verdict in place.

### Pending review

A reviewer can hold comments back and publish them with their verdict. `POST …/line_comments` with `pending=true` (form
value or JSON) adds the comment to the caller's pending review, and creates that review if needed.
`pull_pending_reviews` has one row per user per pull request, with `user_id` cascading.
`PullLineCommentService.CreatePending` enforces the Review changes button's rule: write access (`403`), an open pull
request (`422`) and not a draft (`422`). `pending_review_id` marks a held comment. Publishing it sets `review_id`.

Every read takes the viewer. `PullLineCommentStore.ListByPull` and `GetByID`, and `PullReviewThreadStore.ListByPull` and
`GetByID`, return published comments plus the viewer's own pending ones. A thread is visible only while it holds a
visible comment. Anonymous viewers (user ID zero) see published comments only.

The by-id endpoints (edit, delete, apply, batch apply, reply through `thread_id`, resolve, unresolve) go through
`lineCommentOnURLPull` and `threadOnURLPull`. Another user's pending comment, or a thread of only such comments,
therefore answers `404` exactly as a missing one does. The one exception is `PullReviewThreadStore.ListAllByPull`.
`Reanchor` uses it to keep every thread's anchor current, and never returns its result to a response.

Only its author can edit or delete a pending comment. Applying its suggestion, and resolving a thread of pending
comments, answer `422`.

`POST …/reviews` publishes the caller's pending comments with the verdict in one transaction (`PullReviewStore.Submit`):

1. It inserts or updates the review.
2. It gives each comment the review's ID, clears `pending_review_id` and sets `created_at` to the publish time.
3. It deletes the pending row.

A Comment over a standing Approve or Request changes leaves the verdict, and the comments take the standing row's ID. On
a closed or merged pull request, only Comment is accepted.

A Comment's summary is optional when there are pending comments. Request changes still needs one. The dialog's summary
hint is a neutral note for Comment alone, and Approve shows none. A submit rejected for an empty required summary shows
the hint in red, and Request changes shows its hint only then.

`DELETE …/reviews/pending` discards the review, its comments, and threads left empty. It answers `204`, also when there
is nothing to discard. Deleting an account deletes its pending reviews and their comments before the ghost reassignment.

While a pending review exists the Review changes button reads "Finish review" with the count on every tab, whatever the
pull request's state.

## The side panel

The Files tab draws its diff with the parts that [every diff of many files](./code-browser.md#diffs-of-many-files)
shares. This section has what only a pull request adds.

`#diff-files-outline` has a Files and a Comments tab. `static/diff-view.js` runs the first and `static/pull-files.js`
the second. The server renders the list and the tree, with their comment counts. A thread's row carries `data-thread`
(`open`, `pending` or `resolved`), its path, lines, author and opening words (`threadRowAttrs`). The script builds the
Comments tab from those rows and recounts the badges after every swap, so an answer needs no fragment of the panel.

The server renders the page unified with every file on screen, because the split table holds no conversations until
`diff-threads.js` moves them there. That is also the page without JavaScript. An inline script at the top of
`#diff-root` turns on Split and Single file before the first paint, unless `cz:diff-view` or `cz:pr-files:single` in
`localStorage` says otherwise. Single file is CSS: `[data-single]` hides every `.diff-file` except the `[data-active]`
one. A link to a file or a conversation makes its file the active one and opens it, also when it is viewed.

The View menu holds the layout, full width, single file, wrapping, whitespace, "Fold comments" and "Collapse all". Full
width (`cz:pr-files:wide`) sets `data-wide` on `<html>` before the first paint and is offered from 1400px. It widens
`#diff-root` only: the toolbar keeps the header's width.

### Folding conversations

`static/thread-fold.js` puts a marker in the line-number cell of every line with a conversation. `threadFoldTemplates`
holds the markup it clones. Folding hides the thread's row. "Fold comments" folds them all, and `cz:pr-files:fold`
remembers it.

Opening a folded one wraps the content of the row's cell in a `popover="auto"` in the same cell, rather than copying it.
Ids therefore stay unique, a reply draft survives closing, and `diff-threads.js` can move the row with its card open.
When an answer replaces the row, the card reopens on the new one, unless the answer resolved it. Conversations with no
line in the diff, in the `[data-file-threads]` tables, have no marker and never fold this way.

"N unresolved" and its arrows set the `#thread-{id}` hash. The arrows, the Comments tab and a shared link therefore all
open a conversation the same way: between the lines, or as a card when comments are folded.

## Viewed files

A signed-in reader can tick "Viewed" on a file of the Files tab. `pull_file_views` holds one row per user, pull request
and path, with the blob SHA the user ticked and the time. The row is deleted with the user or the pull request. Rows for
paths that leave the diff stay and are ignored.

`PUT` and `DELETE …/pulls/{n}/viewed_files` set and clear a mark (see the [API reference](./api-reference.md)). The
client sends the blob it rendered. Ticking a stale page therefore marks the content its reader saw, and a later push
still shows as changed. The key is `service.FileViewBlob`: the new side's blob, or the old side's for a deleted file.

`service.FileViewStateOf` compares the stored blob with the file's current one: equal is viewed, different is changed,
none is unmarked. Only content is compared, so a rebase that leaves a file's blob alone keeps it viewed. Viewed files
load collapsed with the box ticked. Changed ones load expanded, with the "Changed since you viewed" pill and the box
unticked. Unticking expands the file. The file list shows "N of M viewed", a progress bar, a tick per viewed file and a
dot per changed one. It doesn't count files with no blob, such as submodules. Anonymous viewers see none of it.

A file that [`.gitattributes`](./code-browser.md#gitattributes) marks at the merge base has a "Generated" or "Diff off"
badge. It loads collapsed, unless it has an unresolved conversation or a pending comment of yours. A conversation on
lines that the view doesn't show also opens it. Single file opens it when the reader comes to it.

## Hunk expanders

Hidden unchanged lines are behind an expander row (`PullDiffExpandFragment`, `DiffExpander`). Each button shows its text
beside the chevron ("6 hidden lines", "20 more lines above", "20 more lines below") and keeps the longer `aria-label`.
After an "up" click, the remaining row carries `detached=1` and drops the hunk header, which would name a start line now
on screen. A click can leave a gap so small that one "all" button replaces the up/down pair. `fdir` then carries the
clicked direction. The button keeps that direction's `data-focus-key`, so `focus-restore.js` still finds it.

Every other diff of many files has the same rows, from a route that names a commit. See
[code-browser](./code-browser.md#hidden-lines), which also has the limits.

## Looking names up

A click on a name in the Files tab shows where it is defined and used, on the side of the diff that has the line. See
[code-navigation](./code-navigation.md). It also works in lines an expander added.

## Suggestions

A `suggestion` fence in a line comment renders as a diff of the line, or the whole range, it replaces. Writers see Apply
suggestion on a right-side suggestion of an open PR. Applying commits to the head branch through
`CodeService.ApplySuggestions` and records `applied_at`, `applied_sha` and `applied_by` on the comment (migration 119),
so a second apply gets `409`.

"Add to batch" is client-side state. "Commit suggestions" posts the ids to `POST …/pulls/{n}/suggestions/apply`, which
applies them in one commit. It works from the bottom of each file up, so a replacement that changes the line count
doesn't move the next one. Two suggestions whose lines overlap fail the whole batch with `422`, and nothing changes.

## `#N` in Descriptions and Comments

Descriptions of issues, pull requests and discussions, their comments and replies, and line comments link `#N`. The link
goes to the issue or pull request with that number in the same repository. Handlers get their renderer from
`Handler.bodyRenderer` and pass it every body on the page. One page therefore makes one lookup per list of bodies
(`ProjectService.RefKinds`, at most 200 distinct numbers). The fragment returned after an edit links the same way as the
page. A number that is both an issue and a pull request links to the issue, as closing keywords read it. A number with
neither, or with only a private issue the viewer can't see, stays plain text, so the text doesn't reveal it. The
renderer doesn't change code spans, code blocks and existing links. Release notes, wiki pages, milestones, gists and the
editor's Preview tab don't link numbers.

## Closing Issues

Closing keywords close issues when a PR merges into the default branch or when commits reach it by a push.

**Keywords:** `close`, `closes`, `closed`, `fix`, `fixes`, `fixed`, `resolve`, `resolves`, `resolved`, case-insensitive.
An optional `:` may follow, then whitespace and `#N` (an issue in the same repo) or `owner/repo#N`. One keyword per
reference: `Fixes #1, #2` closes only #1. `ParseClosingRefs` (`closing_keywords.go`) is the parser. `#N` always means an
issue: issues and PRs are numbered separately. The quoted title after `Revert` is skipped, so `Revert "Fix #5"` doesn't
close issue 5.

**Links:** creating a PR or editing its title or body re-reads the text. The issues it names become the PR's `keyword`
links (`pull_issue_links.source`). They must be issues the editor can see, within their token's targets if it has any.
Links made by hand are `manual`. Linking a keyword-linked issue by hand makes it manual, so editing the text never
removes it.

Cross-repo links show in both sidebars as `owner/repo#N`, to viewers who can read the other repo. They have no picker
toggle: to remove one, edit the PR text.

**On merge** into the default branch, `IssueCloser.CloseForPull` closes every linked issue, manual or keyword, and every
issue named in the merged commits' messages. `ClosingRefsInMerge` reads those messages before the merge writes, since a
fast-forward leaves nothing between base and head afterwards. Squash commits don't carry them. A merge into any other
branch closes nothing.

**On push**, `IssueCloser.CloseForPush` runs after receive-pack over HTTP and SSH. Only a fast-forward of the default
branch by a user counts: creating the branch, force-pushing it and deploy-key pushes close nothing. Commits are read
oldest first. Server-side merges and web commits don't go through receive-pack and close nothing this way.

**Who may close:** the merger, the auto-merge arming user or the pusher. All of these must be true:

- They can write the issue's repo.
- That repo isn't archived.
- Their token, if it is limited to some repos and orgs, covers that repo.

Otherwise the server skips the reference, and the merge or push still succeeds. Auto-merge doesn't keep the arming
token's targets, so it closes with the user's full permissions.

**Once each:** each close is a transaction that locks the issue, records an `issue_events` row and closes it. `closed`
events have unique indexes on `(issue_id, pull_id)` and `(issue_id, commit_sha)`. A PR or a commit therefore closes an
issue at most once, even after someone reopens it. A close fires the `issues` webhook (action `closed`), `issue_closed`
notifications and the `issue_closed` activity event, as a manual close does.

**Timeline:** the issue page shows `issue_events` between the comments: "closed this in #34", "closed this in
acme/api#34" and "closed this in `a1b2c3d`". It also shows manual closes and reopens, which `UpdateIssue` records. The
PR or commit is left out for viewers who can't read the repo it came from.

## Draft Pull Requests

A draft PR signals that the work is still in progress and is not yet ready for merge or review.

### State

A draft PR has `state = "open"` and `is_draft = true`. It shows as a Draft badge in the header and a Draft merge box.
There is no separate banner. It is separate from closed/merged PRs. Converting to ready changes `is_draft` to `false`
without touching `state`.

`draft_at` records when the PR was first marked as a draft. It is never cleared when converting to ready.

A draft hides the merge strategies and the Review changes button. Its merge box offers "Ready for review". On the pulls
list `open` includes drafts, `draft` shows only them and `ready` leaves them out ([list-pattern](./list-pattern.md)).

`PATCH …/pulls/{number}` with `{"is_draft": true}` or `false` converts it. `is_draft` and `state` can't be sent in one
request, and `state=merged` on a draft is `422` `cannot merge a draft pull request`.

## Comparing before a pull request exists

`/pulls/new` shows what the pull request would hold: its commits (the latest 50), diffstat, diff and whether it merges
cleanly, from `CodeService.Compare`. Changing a branch picker fetches `/pulls/new/compare`, which swaps the summary and,
out of band, the changes. The server reads a fork's head in place, through a storer that falls back to the fork's
objects. A preview therefore never copies objects into the base, as creating the pull request does. File diffs over 300
lines start collapsed, as do files that [`.gitattributes`](./code-browser.md#gitattributes) marks, and the preview stops
rendering hunks after 3,000 lines in total. Files that `.gitattributes` marks come last in that count.

The server never compares a head or base branch the repository doesn't have, as from a stale link:

- The picker lists it as `name (missing)` and is marked `aria-invalid`. The error under that picker says "There's no
  branch name in …".
- Focus moves to that picker, and both submit buttons are off.
- `PageNewPullSubmit` refuses it too, with `missingBranch` alone. The submit never runs Compare itself, because
  `CreateFromHead` computes the one comparison.

The form explains each blocked comparison once, under the picker at fault or in the summary. The buttons say only the
action that fixes it ("Choose another base branch"), and "Comparing a → b" shows only for a comparison that loaded. An
alert doesn't repeat a rejected submit's message when the form already gives it.

A branch listing that fails or comes back empty is not a missing branch. The summary says "The branches couldn't be
loaded." beside a Retry button, and the buttons are off. Retry takes focus and re-runs the compare in place, keeping the
title and description. The submit re-renders with the same summary.

A repository with no branches shows a card that links to its home page, where a writer finds the push commands.

The preview has [expanders](./code-browser.md#hidden-lines), but no toolbar, file panel or Viewed boxes.

### The compare page

`GET /{owner}/{repo}/compare/{base}...{head}` (`PageCompare`) shows a comparison without a pull request form, to anyone
who can read the repository, signed in or not. `head` is a branch of the repository, or `owner/name:branch` of another
repository in its fork network. `service.SplitCompareHead` splits at the first `:`, since a ref name can't hold one.
`owner/name:` alone means that repository's default branch. Branch names may contain `/`. With no head the page shows
only the pickers.

The diff has the [shared controls](./code-browser.md#diffs-of-many-files). It draws every file within the diff budget,
without the preview's limit of 3,000 lines, and a file over 400 changed lines starts collapsed. A button beside "Able to
merge" opens the latest 50 commits, and each links to its page, in the fork for a fork's head.

The viewer must be able to read the head repository (`PullService.ResolveCompareHead`). They need no write access, since
the page creates nothing and, as in the preview above, copies no object into the base. These all answer `404` with the
same sentence and echo nothing, so the answer doesn't reveal that a private fork exists:

- a head repository the viewer can't read
- a head repository that doesn't exist
- a missing branch on either side

A readable repository outside the fork network is `422` ("is not a fork of"). The head picker lists the base and every
network repository the viewer can read (`CompareHeadRepos`, capped like the New pull request picker). **Create pull
request** appears for a signed-in viewer who can write the head. When the head is the repository itself, it appears for
any signed-in reader. It opens `/pulls/new` prefilled with `base`, `head` and `head_repo`. Otherwise one line says why.
**Swap** mirrors the comparison: onto the head repository for a fork, or base and head exchanged for a branch of the
repository itself. A signed-out viewer sees "Sign in to open a pull request." in place of the button.
