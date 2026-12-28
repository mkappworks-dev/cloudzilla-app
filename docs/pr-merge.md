# Pull Request Merge Strategies

Cloudzilla supports four merge strategies selectable from the PR detail page, each of which a repository can turn off
([Allowed methods](#allowed-methods)).

**Diff view:** The PR's Files tab (`PagePullFiles`) diffs head's tip against its merge base with base, like
`git diff base...head`, so commits that land on base after head branched off don't show up as reverted by the PR.
Branches with no common history fall back to a diff between the two tips. The Files badge, CODEOWNERS reviewer
auto-request and suggested reviewers use the same file list.

**Merged PRs:** once head is merged into base, both the commit range and the diff between the branches are empty, so a
merge records the base tip it saw and the head tip it merged (`pull_requests.merged_base_sha` and `merged_head_sha`,
migration 120, set by `PullService.RecordMergedRange` after `SetState`). The Commits tab, Files tab and their badges
read from those two SHAs instead of the branches (`pullDiffRefs`). A PR merged earlier is rebuilt at startup by
`PullService.BackfillMergedRanges` (`CodeService.ReconstructMergedRange`): a merge commit whose second parent is the
head tip gives the base tip as its first parent; a fast-forward counts the recorded number of commits down from the
head. A squash merge, a deleted or moved head branch, or a missing commit count can't be rebuilt, so the PR keeps empty
SHAs and its Commits and Files tabs say "unavailable after merge" instead of "No changes."

## Available Strategies

| Strategy        | Button                 | When shown                           | What it does                                            |
| --------------- | ---------------------- | ------------------------------------ | ------------------------------------------------------- |
| Fast-forward    | "Merge (fast-forward)" | Head is a direct descendant of base  | Advances base branch ref — no new commit                |
| Three-way merge | "Create merge commit"  | FF or clean three-way merge possible | Creates a commit with two parents (base + head)         |
| Squash merge    | "Squash and merge"     | FF or clean three-way merge possible | Collapses head commits into a single new commit on base |
| Rebase merge    | "Rebase and merge"     | FF or clean three-way merge possible | Replays each head commit onto base, keeping authors     |

**Rebase merge** (`CodeService.RebaseMergePullRequest`) lists the commits head has over base with `commitRange`, oldest
first, and replays each onto base's tip with the same in-memory three-way merge as above (`mergeTreesNoConflict`, with
the commit's own parent as the merge base). Each replayed commit keeps its author, author date and message; its
committer is the instance and it is instance-signed like a squash commit, so under `require_signed_commits` a rebase
needs an instance signing key and treats the PR's own commits like a squash does. Base is then fast-forwarded to the
last commit through `gitref.Move`, so the pinned head (`ErrRefMoved`) and a push to base mid-merge fail as for the other
strategies. A conflict in any commit answers `422` ("conflicting changes in both branches") and moves no ref. A merge
commit anywhere in the range answers `422` (`ErrRebaseMergeCommit`): replaying it onto a linear history is out of scope,
so use a merge commit or a squash. The merge box offers Rebase whenever the PR has no whole-branch conflict, so a
conflict that only shows up when a later commit is replayed, or a merge commit in the range, is refused when attempted.

**Conflict detection:** `mergeFiles` performs a pure tree-level three-way merge in memory — if the same path (a file,
symlink or submodule pointer) was changed on both sides relative to the merge base, in content or in mode, all merge
buttons are hidden and a conflict warning is shown. That includes a chmod on one side and an edit on the other, which
`git merge` would combine. The developer must rebase locally and push. The Files tab marks each conflicting path in its
file list and file header. Only the merge methods write the merged tree, through `mergeTreesNoConflict`; viewing a PR
writes nothing to the repo.

A file, symlink or submodule on one side where the other side has a directory at the same path is a conflict too, as in
`git merge`. When base adds the file `lib` and head adds `lib/x`, no path changed on both sides, but a tree can't hold
two entries named `lib`.

**History walks:** Viewing and merging a PR read only the history since base and head diverged, not all of either
branch. `findMergeBase` and `isAncestor` (`merge_base.go`) are git's merge-base walk, exact under any clock skew. The
Ahead/Behind counts and the Commits tab come from `commitRange`, which lists what `git rev-list a..b` does, in its
order: under clock skew deeper than its slop, that can include commits base reaches. History made within one second, as
scripts make it, can still be read to the root.

## Allowed methods

`repositories` has `allow_fast_forward`, `allow_merge_commit`, `allow_squash_merge` and `allow_rebase_merge` (migration
160, all default true), edited in the settings page's **Pull requests** section (`POST /{owner}/{repo}/settings/pulls`,
admins and owners). Saving with every method off answers `422` and changes nothing. `RepoService.PullSettings` reads
them; `model.PullSettings.AllowsStrategy` maps a strategy name to its flag, with any unknown name counting as a
fast-forward.

- **The merge box** offers only the allowed methods that fit the PR, and the first allowed one in the order squash,
  merge commit, rebase, fast-forward is preselected. When the PR is ready but none of its fitting methods is allowed,
  the box says so instead of showing a button.
- **The server refuses a disallowed method** with `422` ("this repository does not allow squash merges"), on the PR
  page, the JSON API, the CLI and auto-merge: `mergePull` checks first, and enabling auto-merge checks the method too.
  Saving the settings disarms auto-merge on every open PR armed with a method that is no longer allowed, so none is left
  to fire and be refused; re-enable it with an allowed method. Each disarm, like turning auto-merge off by hand, records
  an `auto_merge_disabled` timeline event by the acting user, with the detail `method_disallowed`, `user` or `stacked`
  ([stacked-prs](./stacked-prs.md#auto-merge)). A disarm by a settings change also sends the user who armed it an
  `auto_merge_disabled` notification, unless they made the change themselves. A disarm by the system, when the arming
  user lost write access, leaves no event.

These options and the branch rules can be copied to another repository with a [settings file](./settings-file.md).

## Deleting the head branch

Every merged or closed PR shows one state card (`components.PullStateCard`) on Overview where the merge box was: merged
links the commit the merge left on base (`merged_commit_sha`, read from base's tip right after the merge, so a PR merged
before migration 164 shows no link), closed offers **Reopen pull request** to writers. Readers see the text and the
link. On a merged PR whose head is a branch of its own repository (not a fork PR, whose head lives elsewhere) the card
offers writers **Delete branch** while the branch exists, **Restore branch** once it is gone and the merged head commit
is known (`merged_head_sha`, so a PR merged before migration 120 has no restore). `DELETE` and `POST`
`.../pulls/{n}/head-branch` do the work (`Handler.deletePullHead`). Deleting refuses with `422` for the default or base
branch, a read-only repository, a branch a protection rule would refuse to delete (`BranchProtection.CheckDelete`, for
the acting user) and a branch another open PR, in this repository or a fork, uses as its head; the button is hidden in
those cases. The deletion is a compare-and-swap (`DeleteBranchAt`), so a push since the page loaded answers `409` and
keeps its commits. Restoring runs `CheckCreate` for the acting user and recreates the branch at `merged_head_sha`.

Both actions record a `head_deleted` / `head_restored` timeline event (detail: the branch name) and fire the `create`
and `delete` webhooks as the Branches page does (`dispatchRefEvent`).

**Automatic deletion.** With `repositories.delete_branch_on_merge` on, `mergePull` deletes the head branch after a
successful merge, as the merging user and under the same checks. It is pinned to the head commit the merge took, so
commits pushed meanwhile keep the branch. Whatever refuses it (protection, another open PR on the branch, a fork head)
is logged and the merge still succeeds.

## Stacks

A pull request in a Stack merges together with every member below it, or not at all: `mergePull` hands it to
`mergeStack`. See [stacked-prs](./stacked-prs.md).

## Private commits

Merging a [private branch](./private-branches.md) into one more people can see makes its commits visible there.
`CodeService.land` decides that under the repository's ref lock, right before the base moves, by checking which invite
lists the new commits belong to, so it holds for every method, Stacks and auto-merge. Without the merger's consent it
returns `ErrPublishUnconfirmed`, and the handler answers `409`.

- **The confirm dialog** adds a note with the commits people will see, and a checkbox that sends `publish_private=true`.
  Enabling auto-merge opens the same dialog, only when the merge would publish; the answer is stored in
  `pull_requests.auto_merge_publish_to` with the audience it was given for: the base's invite list, or 0 for everybody.
  The merge reads it again under the ref lock and is refused when the base has another audience by then.
- **What becomes visible:** `ff`, `rebase` and `merge` publish the commits themselves, `squash` only their combined
  changes and the message.
- **The pull request stays private** after the merge. A manager of its list can reveal it with
  `POST .../pulls/{n}/reveal`, once it is merged or closed.
- **Update branch, conflict resolution and restacks never publish:** they are refused when they would bring private
  commits onto a branch more people can see.

Publishing merges and reveals are audited as `private_branch.merge` and `pull.reveal`.

## Merge Flow

1. `PagePullDetail` (the Overview tab) calls `CodeService.Mergeability(ctx, base, head)` →
   `Mergeability{Ahead, Behind, HasConflicts}` and derives the merge box's `CanFastForward`, `CanThreeWayMerge` and
   `CanSquash` flags from it
2. The merge box offers only the strategies those flags allow
3. On button click → HTMX `PATCH /api/v1/repos/{owner}/{repo}/pulls/{number}` with `state=merged` and
   `merge_strategy=ff|merge|squash|rebase`
4. `UpdatePull` calls `h.mergePull`, which runs the checks and dispatches to `MergePullRequest`,
   `ThreeWayMergePullRequest`, `SquashMergePullRequest`, or `RebaseMergePullRequest`
5. On success → `PullService.SetState(merged)`, the `merged` timeline event, the `pull_request` webhook, the
   notification and activity event, then [closing issues](#closing-issues) → HTMX callers get `204 No Content`
6. On failure (conflict, missing branch, etc.) → 422 → the layout shows an error toast. If a push moved the base branch
   mid-merge, or the head branch since its statuses were checked → 409 and the PR stays open (see below)

**HTMX responses:** `UpdatePull` (merge, close, reopen, draft toggle, auto-merge) and `SubmitReview` answer an HTMX
request with `204 No Content`. The page's `hx-on::after:request` stashes a toast in `sessionStorage` and reloads, so
every box, badge and the timeline are rendered fresh instead of by a partial that can go stale.

**Concurrent pushes:** every server-side commit (merges, applied suggestions, web file commits, wiki edits) advances its
branch through `gitref.Move`, a compare-and-swap against the tip it read. If a push moved the branch in between, the
update is refused with `ErrRefMoved`, handlers answer 409 ("branch was updated while saving; reload and try again"), and
the pushed commits stay. An unconditional write would be a force push that skips the `block_force_push` check, which
only runs in receive-pack.

The head branch gets the same guard: `UpdatePull` and `tryAutoMerge` resolve head to a commit, check that commit's
required statuses with `BranchProtection.CheckMerge`, and pass its hash to the merge method. If a push moved head since,
the merge fails with `ErrRefMoved` (409 from `UpdatePull`; auto-merge leaves the PR open) instead of merging commits the
required checks never saw.

**One merge path:** `UpdatePull` and `tryAutoMerge` both go through `h.mergePull` (`pull_handler.go`), so every merge,
manual or automatic, gets the same checks and side effects. Auto-merge acts as the user who armed it
(`pull_requests.auto_merge_by`, set by `EnableAutoMerge`), with `auto-merge <auto-merge@localhost>` as the git author of
merge and squash commits. If no arming user is recorded (armed before migration 102, or the user was deleted) or they
can no longer write the repo, `tryAutoMerge` disarms auto-merge instead of merging.

**Tree order:** those commits write their trees through `writeTree`, which sorts entries the way git does: a directory
compares as its name plus `/`, so `docs.md` comes before `docs/`. go-git refuses to encode a tree in any other order
("entries in tree are not sorted").

## Pull requests from a fork

A pull request can take its head branch from another repository of the base's fork network: the base itself, a fork of
it, a fork of a fork, a sibling fork, or the source it was forked from. Two repositories are in one network when
following `fork_of_id` from each reaches the same root. `pull_requests.head_repo_id` names the head repository
(migration 141; NULL once it is hard-deleted) and `head_repo_label` snapshots its `owner/name`.

- **Opening.** `PullService.CreateFromHead` needs `CanRead` on the base and `CanWrite` on the head repository, and the
  head branch must exist there. A repository outside the network is `422`, a head the author can't write is `403`. The
  base can limit who opens one ([contributions](./contributions.md)).
- **The head is copied into the base.** `CodeService.CopyPullHead` copies the head commit and every object the base
  lacks into the base's object store (pure go-git, `revlist` against the base's branch tips), and `refs/pull/<n>/head`
  in the base points at it. `PullRequest.HeadRef()` is that ref for a fork pull request and the branch name for any
  other, so the merge strategies, `Mergeability`, the commit list and the diff above run on one repository, unchanged.
  `resolveRef` accepts a `refs/pull/` name as a whole.
- **Merging writes only the base.** The fork's refs are never touched. `merged_base_sha` and `merged_head_sha` are
  recorded as usual and the commits live in the base, so the tabs of a merged fork pull request survive the fork's
  deletion. A default merge message names the head as `owner/name:branch`, not the internal ref.
- **Nothing writes to the fork.** **Update branch** and applying suggestions would commit to the head branch, so both
  answer `422` for a fork pull request, and the merge box shows a note instead of the button.
- **Pushes to the fork** copy the new commit into each base and move the ref and `head_sha`
  ([git-transport](./git-transport.md#after-a-push)). A push to a base branch that shares a fork pull request's head
  branch name leaves it alone. Nothing moves while the author or the pusher is banned from the base
  ([bans](./contributions.md#bans)).
- **The head goes away.** Soft-deleting the head repository, or deleting its branch, closes the open pull request with a
  `closed` timeline event ("head repository was deleted", "head branch was deleted") attributed to the ghost user. A
  hard delete (purge) sets `head_repo_id` to NULL and closes nothing: the pull request stays open and still merges,
  because the base holds the objects. A rename or transfer changes nothing, because the id is stored: the page reads the
  current name.
- **Private heads.** A reader of the base who can't read the head repository sees the pull request, its diff and
  commits, with the head shown as "a fork"; the JSON has `head_repo_hidden: true` and no `head_repo`.
- **Imported pull requests** whose head branch isn't in the repository use the same state: `head_repo_id` is NULL,
  `head_repo_label` is the source's name, and `refs/pull/<n>/head` came with the
  [import](./repo-import.md#pull-requests).
- **Not offered:** allowing maintainers to push to the fork's branch, and pull requests between repositories outside one
  network.

## Syncing a fork with its parent

A fork's home page (`PageRepo`) shows a strip under the header, "This branch is N commits ahead of, M behind
`owner/name:branch`", for the fork's default branch against the parent's default branch. It appears only while the
parent exists and the viewer can read it, and the two branches share history. Counts come from
`CodeService.ForkDivergence`: the merge-base and `commitRange` walks of "History walks" above, run on the fork's object
store with the parent's as a read-only fallback, so viewing copies nothing. A count of 1000 or more shows as "1000+".

A viewer with write access sees **Sync fork** while the fork is behind. It posts to `POST /{owner}/{repo}/sync-fork`
(CSRF-protected form; `hx-post` when HTMX is present, which stashes the "Synced" toast for the reload; a plain POST
redirects back to the fork). `CodeService.SyncFork` then:

- fast-forwards the fork's branch to the parent's tip when the fork has no commits of its own;
- otherwise writes a merge commit (parents: fork tip, parent tip) authored by the viewer, signed like other server-made
  commits, through the same three-way merge as a PR;
- refuses with `422` on a conflict, and with `409` when the fork is not behind or the branch moved mid-sync, changing no
  ref. The parent's objects are copied into the fork (`copyObjects`, shared with `CopyPullHead`) only once the sync can
  go ahead.

When the fork has commits of its own the strip also links **Compare**, the [compare page](#the-compare-page) with the
parent's default branch as base and the fork's as head, and New pull request links the compare page for the branches
picked ("Compare without opening a pull request").

The handler first runs `BranchProtection.CheckWebCommit` for the branch (a fast-forward is a push), the storage quota
check, and the content-writable check, then `PushService.AfterWebCommit`, so webhooks, pull request head updates and CI
fire as for any web commit. Only the default branch is synced.

## CodeService Methods

- `GetPullDiff(ctx, owner, repo, base, head)` → `*PRDiffResult`
- `PullDiffStats(ctx, owner, repo, base, head)` → `(DiffStats, error)` (`GetPullDiff`'s file and line totals without the
  hunks; feeds the Files badge on the other PR tabs)
- `Mergeability(ctx, owner, repo, base, head)` → `(Mergeability, error)`
- `PullCommits(ctx, owner, repo, base, head)` → `([]CommitSummary, error)` (the commits head has and base doesn't,
  newest first)
- `MergePullRequest(ctx, owner, repo, base, head, headHash)` → `error` (fast-forward only)
- `ThreeWayMergePullRequest(ctx, owner, repo, base, head, headHash, author GitAuthor, message)` → `error`
- `SquashMergePullRequest(ctx, owner, repo, base, head, headHash, author GitAuthor, message)` → `error`
- `RebaseMergePullRequest(ctx, owner, repo, base, head, headHash)` → `error` (`ErrRebaseMergeCommit`)
- `DeleteBranchAt(ctx, owner, repo, name, at)` → `error` (removes the branch only while it still points at `at`)
- `ForkDivergence(ctx, forkOwner, forkName, forkBranch, parentOwner, parentName, parentBranch)` →
  `(ForkDivergence, error)`
- `SyncFork(ctx, ...same..., author GitAuthor)` → `(RefUpdate, error)` (`ErrForkUpToDate`, `ErrForkSyncConflict`)
- `checkFastForward(repo, baseCommit, headCommit)` → `bool` (private; `isAncestor`, as `git merge-base --is-ancestor`)
- `findMergeBase(repo, a, b)` → `(*object.Commit, error)` (private; best common ancestor, as `git merge-base`)
- `mergeTreesNoConflict(repo, mergeBase, base, head)` → `(plumbing.Hash, bool, error)` (private)
- `mergeFiles(mergeBase, base, head)` → `(map[string]mergeFile, bool, error)` (private; `mergeTreesNoConflict` without
  the tree writes, used by `Mergeability`)
- `flattenTree(tree)` → `(map[string]mergeFile, error)` (private; every entry but directories, so symlinks and
  submodules survive a rebuild)
- `changedPaths(from, to)` → `map[string]bool` (private; paths added, deleted, or changed in content or mode)
- `buildTree(repo, files)` → `(plumbing.Hash, error)` (private; recursively encodes tree objects)
- `hasPathUnderFile(files)` → `bool` (private; whether a path lies below another, such as `lib/x` below `lib`)

`UpdatePull` gets the `GitAuthor` from `UserService.CommitAuthor`, which honours the merger's keep-email-private setting
(see [api-reference](./api-reference.md#commit-email-privacy)).

## The PR page's merge box

**Overview** (`/pulls/{n}`) runs the description, folded past a fixed height, then the merge box, then
[Activity](#activity). **Conversation** (`/pulls/{n}/conversation`) holds the [conversations](#the-conversation-tab).
Add comment, at the end of the tab row on every tab, opens the only new-comment box
(`fragments/pull_comment_box.templ`); without JavaScript it links to a plain form on Conversation. Both pages have the
[sidebar](#the-sidebar). Links to a comment point at Conversation; Overview forwards an old `#comment-N` link with a
script, since a fragment never reaches the server. `pagePull` serves both.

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

Auto-merge is offered only in "Review required" and "Waiting on checks": failing required checks need a push or a re-run
first. Its button is outlined, since only merging is green. Once armed (`boxStateOf`), a pull request that only has to
wait gets a neutral "Will merge after 1 more approval" header with the strategy and who turned it on, for every viewer.
One that needs a person first (conflicts, a restack, requested changes, failing checks) keeps its own header, as does
one whose armed strategy no longer fits, and says so in the footer. Both offer Disable. With no branch protection rule
there are no required reviews or checks, so the box goes from Ready straight to Merge.

**Colours.** Merging is the only green button. Ready for review is the solid black or white one on a clean draft and
outlined while the draft has something to fix. A merged pull request is purple, an Outdated thread grey, and a file that
changed since you viewed it blue.

**Phone footer.** Below 640px every footer button is full width, in one column. The auto-merge button hides its strategy
there, but keeps it in its accessible name.

**Header text.** The line under the title says what is still needed and the rows give the detail. `stillNeeded` lists
every missing approval, check and branch requirement and the Stack member that blocks, so "It can merge after …" never
promises too early. The armed header leaves out the merge list, which is about the person viewing.

**Ready title.** A green box says "Ready to merge" alone only when nothing is left to note. Behind the base branch, or
with unresolved threads no rule blocks on, it names what remains: "Ready to merge, 2 behind the base branch". That box
keeps its green icon and Merge button, since nothing blocks, but its header turns neutral so the remainder doesn't read
as fine print under a success colour.

**Requirements.** The rows that pass fold into one "N requirements met" line ("All N" when nothing blocks); blockers and
notes stay in view. A lone passing row shows as itself. In a [Stack](./stacked-prs.md#merge-box) the rows sit under a
"Requirements for #N" label.

**Links.** A row links to where it is fixed, when one page fixes it: required checks to Checks, unresolved conversations
to the first one, an unverified commit to that commit, several to the Commits tab. Missing approvals, code owner
approval and the merge list stay plain text.

**Check rows.** Required checks get one row ("4 of 6 required checks passed") that names up to five of those holding the
merge back, failing ones first (`MergeabilityBoxData.HeldChecks`, loaded only for the box itself). One that has no
status on the head commit says "Not reported yet". Checks that ran on the head commit without being required get their
own, linked to the Checks tab and ending "Not required to merge" (`MergeabilityBoxData.OtherChecks`), so a box is never
silent about CI that ran. With neither, the box says no checks are configured. The behind row calls updating the branch
optional, except with conflicts, where resolving them updates it.

**Status line.** Every PR tab shows one line under "wants to merge" (`components.PullStatus`): the Stack button, the CI
status, then **Blocked**, so the header is the same height on all of them. When only one of the three is there, it joins
the line above. Blocked names the only blocker and links to it; with several it reads "Blocked: Conflicts with main +2"
and opens the list. Both buttons are `<details>`, so they open without JavaScript. Resolving, reopening, adding or
deleting a published code conversation sends the line again (`PullStatusPartial`), since a rule can block on unresolved
ones.

`Handler.loadMergeInputs` reads everything the merge box depends on (draft, `Mergeability`, standing requests for
changes, required review and check counts) into a `MergeabilityBoxData`. Overview and Conversation render the header
from it; the Commits, Checks and Files tabs call `loadMergeInputs` through `pullBlockers`. `components.MergeBlockers`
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

No blocker shows for a pull request that is up to date, ready, merged or closed, or when `Mergeability` failed and
nothing else blocks. In that unavailable case the box shows "unavailable" while the header still names the non-git
blockers. They are the same for every viewer who can read the pull request. `CodeService.Mergeability` is memoized per
(repository, base tip, head tip), so the extra tabs pay for the merge check once per push, not once per page load.

**Tabs.** The tab row sticks to the top of the screen. `html:has([data-pull-tabs])` in `tailwind/input.css` sets the
scroll padding that keeps a linked thread, comment or file below it; anything else that sticks starts at `top-16`.

**Viewers without write access** see "Ready, waiting for a maintainer" in a neutral header where a writer sees "Ready to
merge", and a lock line in place of the buttons. Their other states read the same, since those say what blocks the
merge.

**Conflicts:** the box lists three conflicting paths, each linked to its file on the Files tab, and folds the rest
behind "Show N more files" (`Mergeability.ConflictPaths`, from the same in-memory merge as the check, so there is no
second merge). Under them, "Resolve on your machine" unfolds the commands for merging base into head locally
(`git fetch`, `git switch`, `git merge`, `git push`) and a Check again button; it starts open for a viewer who has no
**Resolve conflicts** button. A draft with conflicts shows the same paths and steps beneath a "Draft with merge
conflicts" header, and its footer puts the conflict note before Ready for review. A writer on an open same-repository
pull request whose conflicts the page can express also sees **Resolve conflicts**
(`MergeabilityBoxData.CanResolveConflicts`, from `PullConflicts`, read only for writers); otherwise `ResolveNote` says
why: the head is in a fork, or the cause `PullConflicts.Unresolvable` names. See
[Resolving conflicts in the browser](#resolving-conflicts-in-the-browser).

**Empty comparison:** `PullService.CreateFromHead` returns `ErrPullNoChanges` when head has no commit base lacks. The
JSON API answers `422` and the form re-renders with the compare page's sentence. On the new pull request form, a compare
summary with no commits disables Create pull request and Save as draft and focuses the head selector; picking another
branch re-enables them and keeps the typed text.

**Head preselected on a new pull request:** without `?head=`, `CodeService.NewestBranchAhead` picks the branch with the
newest tip commit that base does not contain, looking at the 20 newest tips. Git keeps no push time per branch, so the
commit time stands in for it. A branch with no history in common with the base, such as an orphan `gh-pages`, is
skipped. When none is ahead the picker starts on "Choose a branch" and submitting is off.

**Update branch:** a writer sees it beside Merge whenever head is behind base without conflicts
(`MergeabilityBoxData.CanUpdateBranch`). `POST …/pulls/{n}/update-branch` calls `CodeService.UpdatePullBranch`, which
merges base into head as a two-parent commit by the caller (`Merge branch 'main' into 'feature'`, parents head then
base) through `gitref.Move`, so a push that lands meanwhile gets `409`. A conflict gets `422` and leaves head alone;
head already containing base gets `409` (`ErrBranchUpToDate`). Like applied suggestions, the commit runs the push side
effects (`PushService.AfterWebCommit`) and needs `repo:write` on a token.

**Dismissing a review:** "Changes requested" lists each blocking reviewer, and a repo admin or owner (`CanManage`) gets
Dismiss review beside each. A writer cannot, since writers can merge and would clear the check on themselves. The
dialog's reason is required (at most 500 characters). `PullReviewService.Dismiss` turns a `changes_requested` review
into `dismissed` (migration 121, with `dismissed_by_name`, `dismissed_reason` and `dismissed_at`), which neither
`HasChangesRequested` nor `CountApprovals` counts, so the merge unblocks and auto-merge gets a turn. Activity keeps the
request for changes and adds "dismissed the review by …: reason", and the action is audited as `pull.review.dismiss`
(target the pull request, metadata `review_id`, `reviewer`, `reason`). An admin can only dismiss a standing request for
changes, not an approval. When the reviewer submits again, the new verdict replaces the dismissal.

**Imported verdicts:** a `pull_reviews` row with an `imported_author_id` is shown but never counts, as an approval or as
requested changes, also after its author [claimed](./repo-import.md#outside-authors) it. A review the claimer submits
here replaces the row and counts, unless the pull request is their own.

**The author's own verdicts:** `SubmitReview` refuses an Approve or Request changes from the pull request's author
(`ErrOwnPullVerdict`). For an imported pull request that includes the account in `imported_authors.offered_to` or
`claimed_by`, while the ghost user still holds the row and after a dismissal (`PullRequest.IsAuthor`). A verdict that
account gave earlier never counts: the store's `reviewCounts` leaves it out of the approval count, the code owner check,
requested changes, a team request's "reviewed" and the review state on lists, and the Reviewers card hides it. Claiming
the pull request turns it into `dismissed`, unless the pull request is merged.

**Stale approvals:** a review records the head commit it was given on (`pull_reviews.commit_sha`, migration 152): the
`head_sha` the review dialog was rendered with, or the pull request's cached head when the request names none. A branch
protection rule with `ignore_stale_approvals` counts only approvals whose commit is the head the merge would take, so an
author can't collect approvals, push more code and merge; each reviewer approves the new head again. `CheckMerge`
compares against the head it resolves from git, and a head it can't resolve counts no approvals. The merge box and the
pull request list count the same way, and the box's review row adds "1 approval predates the latest push and no longer
counts". New rules turn it on (the create form ticks it, and the API defaults it to `true`); rules from before migration
152 keep counting every approval until an admin turns it on. A review from before the migration has no commit, so it
never counts under the flag. A `commented` review over a standing verdict keeps the verdict's commit.

**Rules beyond reviews and checks:** a branch protection rule can add four more checks, all in
`BranchProtectionService.CheckMerge`, which takes the merger (`MergeBy{UserID, Strategy}`; auto-merge merges as the user
who armed it). Each has its own sentinel error and its own merge-box blocker, shown in the box and in the header
(`BranchProtectionService.MergeBlocks` feeds both, so they can't disagree):

| Rule                        | Refuses while                                                                                    | Error                  | Blocker                                                      |
| --------------------------- | ------------------------------------------------------------------------------------------------ | ---------------------- | ------------------------------------------------------------ |
| merge allowlist             | the merger is not a listed user or a member of a listed team (no list: anyone with write access) | `ErrMergeNotAllowed`   | none; the merge is refused when attempted                    |
| `require_resolved_threads`  | a review thread with a published comment is unresolved                                           | `ErrUnresolvedThreads` | "N unresolved conversations"                                 |
| `require_signed_commits`    | a commit the pull request brings isn't `verified`, or a merge or squash can't be instance-signed | `ErrUnsignedCommit`    | "Commit abc1234 is not verified" / "No instance signing key" |
| `require_code_owner_review` | an owner of a changed file hasn't approved                                                       | `ErrCodeOwnerReview`   | "Needs code owner approval: @ada, @org/core"                 |

A merge, squash or rebase commit is made and signed by the server, so under `require_signed_commits` it needs an
instance signing key (`security.secret_key` set, key readable); without one only a fast-forward merge passes, and the
blocker says so. The box asks about a fast-forward when one is possible and a merge commit otherwise.

The signed-commit and code-owner rules read the commits and the diff between the base and the head commit the merge was
checked at (`headSHA`), never the live head ref, and fail closed when that commit can't be resolved; the merge itself
takes exactly that commit or fails with `ErrRefMoved`.

Code owners come from CODEOWNERS on the pull request's **base** branch, so the head can't rewrite its own reviewers. The
last matching rule owns a path, a rename counts both paths, and one approval from any owner of that rule is enough;
approvals count the way `CheckMerge` counts them for required reviews, so `ignore_stale_approvals` applies. An owner is
a username (a [former one](./username-rename.md) counts while it redirects), or `org/team` for a team of the
repository's organization (its members all count). An entry that names no one who exists is ignored rather than locking
the branch. Patterns follow the common CODEOWNERS forms: a pattern without a slash matches a name at any depth, a
leading slash anchors it, a trailing slash or `/**` covers a directory's tree, and a leading `**/` allows any depth.

With `allow_admin_bypass` on, a repository admin skips all of these and the review and status checks, recorded as in
[git-transport](./git-transport.md#concurrent-ref-updates): only once the ordinary check has refused, and in the audit
log as `branch_protection.bypass`.

**Push rules** ([repo-rules](./repo-rules.md)) are judged in `mergePull` too: a fork's commits against whoever merges,
and every squash title. The box shows the refusal as a blocker when no method on offer would pass. Unlike the checks
above, auto-merge is judged as nobody here, since its head can change after someone turned it on; `mergePull` leaves a
refused one open, and turning it on for a pull request it couldn't merge answers `422`.

**Push protection** scans the commits no branch or tag holds, after the push rules, and refuses a merge that adds a
blocked secret; see [secret-scanning](./secret-scanning.md#branches-and-tags-the-server-moves).

**Confirm step:** the Merge button opens a dialog showing the strategy and, for `merge` and `squash`, an editable commit
title and message. A merge commit defaults to `Merge branch 'head' into 'base'` (`service.DefaultMergeMessage`); a
squash defaults to `<PR title> (#n)` with the PR's commit subjects, oldest first, as the body (`DefaultSquashMessage`,
capped at 100 subjects). A fast-forward shows no fields because it creates no commit. The dialog patches `merge_title`
and `merge_message`; closing keywords in them close issues like those in commit messages. Enabling auto-merge patches at
once and keeps the default message.

**Merged header:** the merged event's `detail` holds the commits that merged, counted before the merge, since a
fast-forward or merge commit leaves no range between base and head afterwards. The header names the event's actor, not
the author. A PR merged before the count was recorded falls back to its author and the commit count of its recorded
range; with neither, the header reads "merged into main" with no count.

**Reviewing:** the "Review changes" button and its dialog are part of `PullChrome`, so every tab has them. The dialog
posts to `/reviews`. Write access is required, and the PR author may only comment. A `commented` review never replaces
the reviewer's standing Approve or Request changes; its summary is posted as a comment beside them. See
[review summaries](#review-summaries).

**Review requests:** asking someone to review stores a `pull_reviews` row in state `requested`. Withdrawing the request
deletes only that row, and the reviewer's submitted review replaces it. A team is asked through
`pull_review_requested_teams` instead, and any member's review answers it; see
[organizations](./organizations.md#repository-grants).

## Resolving conflicts in the browser

`CodeService.PullConflicts` lists what a writer would have to settle to merge base into head. Detection is unchanged and
path-level (`mergeFilesDetailed`): a path both branches changed is a conflict even when the edits don't overlap, which
is stricter than `git merge`. The resolver is line-level: `Merge3` merges a text file line by line, so only overlapping
regions become hunks, and a file with none is `MergedAutomatically` (as is one both sides changed identically).

| Kind            | When                                                  | The writer chooses          |
| --------------- | ----------------------------------------------------- | --------------------------- |
| `text`          | both sides edited a text file                         | per hunk, or edits the file |
| `binary`        | both sides edited a file with a NUL in its first 8000 | one side's version          |
| `modify-delete` | one side edited the file, the other deleted it        | keep the file or delete it  |
| `mode`          | the sides differ in file mode                         | one side's mode and content |

A conflict the page can't express is reported as `PullConflicts.Unresolvable` (its path and cause) and the merge box
keeps the command steps: a file against a directory, a symlink or submodule, a text file over 1 MiB, more than 50
conflicting files, and branches with no common history. Reading writes nothing to the repository.

`POST /api/v1/repos/{o}/{r}/pulls/{n}/resolve-conflicts` (`CodeService.ResolvePullConflicts`) commits the resolution:
one merge commit on the head branch, parents head then base, authored by the caller, message
`Merge branch 'main' into 'feature'` unless sent. The files only head changed carry over; each conflicting path takes
its `head`, `base`, `delete` or `content` choice, and the set of paths must be exactly the conflict set recomputed at
the `base_sha` and `head_sha` the caller read (`409` if either tip moved, `422` otherwise). It advances the head branch
through `gitref.Move`, so a push that lands meanwhile also gets `409`, and it runs the branch protection check, the
[push rules](./repo-rules.md), the push side effects and the writable gates of Update branch. A draft may use it; a fork
pull request may not (`422`). Neither may one marked Needs restack, whose page
[replays its commits instead](./stacked-prs.md#resolving-a-restack-conflict-in-the-browser).

## Wrapped diff lines

Wrap lines is on by default below `sm`, where the read-only tables (commits, wiki history, the edit preview) always
wrap. The rows after a line's first hang past where its code starts, so only signs sit in the sign column. `.diff-code`
cells hold the sign and the code, `.diff-text` cells the code alone; the rules are in `tailwind/input.css`.
`static/diff-wrap.js` adds what CSS can't: it holds a sign and the indentation to the first token, and offers breaks
after the punctuation inside long tokens before any word is split. Call `window.czDiffWrap()` after making cells wrap;
htmx swaps are covered.

## Review threads

A line comment belongs to a review thread (`pull_review_threads`), and the thread owns the position: `path`, `diff_side`
and `line`. A new comment starts a thread; a reply names it with `thread_id`. A second comment started on the same line
makes a second thread, so the Files tab groups comments by thread id and lists several threads on one line in creation
order. Each thread's row carries the anchor `#thread-<id>`; opening the page at that anchor scrolls to the thread,
highlights it and expands it if resolved.

A thread can cover several lines: `line` is the last one and `start_line` the first, with `0` for a single line. In the
Files tab, `static/diff-line-ranges.js` picks a range by dragging from a line's gutter or Shift-clicking a second line;
both ends must be on the same side of one hunk. The API checks only that `start_line` isn't after `line` and that the
range is at most 500 lines.

The server renders each thread and comment slot once, in the unified table. `static/diff-threads.js` moves those rows to
the split table and back when the layout changes, matching a row's `data-line` to the diff row whose `data-lines` names
it, so ids stay unique and a draft survives the switch.

Comments and replies can be created only on an open pull request (`422` otherwise). Deleting a comment leaves its
replies, and deleting a thread's last comment deletes the thread in the same transaction.

A thread is resolved with `POST …/pulls/{n}/review_threads/{id}/resolve` and reopened with `…/unresolve`. The thread's
starter, the pull request's author and writers may do either, in any pull request state; anyone else gets `403`
(`Handler.mayResolve`, which [general comments](#resolving-a-general-comment) share). **Reply and resolve** posts the
reply with `resolve=true` and does both in one transaction, or neither. Such a reply is never held in a pending review.
`resolved_by_id` and `started_by_id` follow the account-deletion ghost reassignment with their name columns. A resolved
thread renders as one line naming the resolver, with Show to expand it.

The toolbar says "N unresolved" while the pull request is open, which blocks merging only under
`require_resolved_threads`.

Opening `#thread-<id>` on the Files tab expands the thread and shows its path and line at the top of the card, because
the scroll can carry the file header off screen. Paths wrap between segments (`components.PathLine`) and are never cut.

A thread follows its line across pushes. `anchor_blob` is the blob its line number refers to: the head's file for a
right-side thread, the merge base's for a left-side one (`FileDiff.OldBlob`/`NewBlob` carry the same hashes). When the
Files tab loads an open pull request, for any viewer, `PullLineCommentService.Reanchor` compares each thread's
`anchor_blob` with the diff's current blob for its path. A changed blob re-anchors the line through a line diff
(`ReanchorLines`) and writes `line` and `anchor_blob`, or sets `outdated_at` when the line was changed or removed. A
range moves whole: a change to any of its lines, or a line added between them, makes it Outdated. A thread on a path no
longer in the diff is outdated, and a migrated thread with an empty anchor takes the current blob without moving. Each
write is conditional on the `anchor_blob` it read, so a slower request cannot undo a newer one. Outdated stays set even
if a later push restores the line, and merged and closed pull requests are left alone. An Outdated thread, and one whose
line is in no hunk, renders collapsed above its file's first hunk (with an "Outdated" pill for the former); one on a
file no longer in the diff renders above the first file. All can still be replied to and resolved. Applying a
suggestion, alone or in a batch, answers `409` when its thread is Outdated or its `anchor_blob` is not the head's
current blob for the path; reloading the Files tab re-anchors it.

### The Conversation tab

It lists every conversation, in any pull request state, under Unresolved or Resolved: general comments and review
summaries first, then review threads. A thread that holds only pending comments is left out, for its author too, and so
are pending replies. Each is a `<details>` (`fragments.Conversation`, `fragments.ThreadConversation`) that starts
folded, so the page reads without JavaScript. `static/conversations.js` opens the card a `#comment-<id>` or
`#thread-<id>` link names, sorts both groups, and after every swap files the card under its group and updates the
counts. A comment on code shows the commented line under up to three lines of context: `CodeService.ThreadSnippets`
reads it from the thread's `anchor_blob`, so an Outdated thread shows the line it was written about.

Every action answers with the card. The thread endpoints also serve the Files tab, so a card adds `?view=conversation`
to get itself and not a row of the diff. "Reopened" shows on the card that was just unresolved and is not stored.

The tab's count is the number of conversations, resolved ones included. `CommentStore.CountConversations` counts them in
one query for the other tabs, and must agree with `view.ConversationList.Counts`.

### New comments

A comment is new to a signed-in user when someone else published it after they last saw its conversation
(`pull_conversation_reads`, migration 182), or after their first visit to the pull request (`pull_visits`) if they never
opened it. Without a first visit nothing is new. An author's first visit is the pull request's creation; authors of pull
requests from before migration 182 got a visit then, so the upgrade marked nothing as new. An edit keeps `created_at`,
so it isn't new again, and a review's comments take theirs when it is submitted. The rule is written twice and must
agree: in SQL in `CountConversations`, the one query behind the "N new" tag of the other tabs, and in
`model.ConversationReads.IsNew`, which marks each card.

Both rows are written by a `POST` from the browser (`…/visit`, `…/comments/{id}/seen`, `…/review_threads/{id}/seen`),
never by a page load, so without JavaScript nothing is marked. `at` is the newest comment the page showed, so one
written meanwhile stays new. `static/conversation-seen.js` sends them when a card on Conversation opens, or when a
conversation on Files changed comes on screen.

### The sidebar

It opens with "What needs a look" (`needsALook`), which stays in view from `lg` up and stays out of the folded Details
below it: what is unresolved, then for a writer who isn't the author what changed since their review, then their pending
comments. A reader gets the first row only and an author adds only the pending one. `conversations.js` rewrites the
first row after an answer, so its wording must match `lookComments`.

The Stack, Reviewers (changes requested, waiting, approved, then the rest), the metadata groups and the buttons follow
as cards; Conversation keeps only the people and Unsubscribe. The label, assignee, milestone and subscription fragments
are shared with issues and discussions, which have no cards, so they pick their classes by kind. `sidebar-folds.js`
folds long lists and the far ends of a Stack, and folds again after a swap; without JavaScript every row shows.

### Changed since your review

`pull_reviews.reviewed_sha` (migration 181) is the head of the user's last submitted review. It is not `commit_sha`,
which stays with a standing verdict when its author comments later. `reviewed_base_sha` (migration 183) is where the
pull request's diff started at that commit. A Stack rewrites the base branch, so it can't be worked out later; a restack
moves both. A review from before the migration falls back to the merge base of the reviewed commit and the base branch.

`CodeService.ChangedSince` compares each file of the diff in the two trees by object id and mode, so a push that puts
the reviewed content back, or a restack that keeps it, changes nothing, and a base branch merged into the head counts
when it changed a file of the diff. A file that was in the reviewed diff and has left it counts too (`Dropped`), unless
its changes landed on the base. The paths come from the diff the tab already reads (`DiffStats.Files`, or the files on
Files changed).

The result (`view.SinceReview`) gives the "N changed" tag on Files changed, where it stands in for the total, the
sidebar row, the filter in the side panel and "Since your review" in the [changes menu](#which-changes-show). A review
with no commit recorded, or whose commit a force push and a clean-up removed, says "The branch changed since your
review" with no count and no filter.

The filter's views are links the server renders: `/files?show=changed` is "Only new changes" and `?show=files` is "Whole
files". Both show the whole diff to someone with nothing to compare. "Only new changes" is `CodeService.DiffSince`: the
base's changes are merged into the file as reviewed with `textmerge`, and the result is compared with the head, so the
base's lines are left out. Each `FileDiff.Since` says what the file's note must explain:

| `Since.Base` | Meaning                                                                                      |
| ------------ | -------------------------------------------------------------------------------------------- |
| `hidden`     | The base also changed the file; its changes are left out                                     |
| `only`       | Only the base changed the file                                                               |
| `mixed`      | Both changed the same lines, or the file can't be merged by line, so it shows its whole diff |

The right side is always the head's blob, so comments on added and unchanged lines, expanders and Viewed marks work as
on the whole diff. The left side may exist in no commit, so a removed line takes no comment, except in a `mixed` file,
and a dropped file takes none at all. Conversations on lines out of view become a count with a link to the whole file
(`view.ThreadsInSince`). A link to a file that isn't listed leaves the "Whole files" view for the whole diff.

### Which changes show

The menu above the diff offers all changes, those since your review, only one commit, and any range of commits. It is a
`<details>` with links and a plain `GET` form, so it works without JavaScript.

`/files?from=<sha>&to=<sha>` shows the commits after `from`, up to and including `to`. Without `from` it is the pull
request as it was at `to`; without `to` it runs to the latest commit. Both must be commits of the pull request
(`view.NewCommitRange`). One that isn't, as after a force push, shows all changes with a notice. A range wins over
`show`, and the panel's "since your review" filter is hidden in it.

`CodeService.RangeDiff` compares the pull request at `from` with the pull request at `to` the way `DiffSince` does for a
review, so what a commit merged in from the base is left out, and a file only the base changed isn't listed. A file
whose changes the range undid stays, with a note.

Conversations and Viewed marks are anchored to the latest commit. A range that stops before it (`CommitRange.Old`) has
no comments, comment buttons, Viewed boxes or conflict marks. "View file" opens the file at `to`, and its expanders send
`at=<to>`, which the expand endpoint checks against the pull request's commits.

### Activity

Overview ends with one line per thing that happened, newest first, "opened this pull request" last. `view.PullActivity`
merges `pull_events` with the comments, reviews, dismissals and resolved conversations, which have no event of their
own: a resolve is read from `resolved_at`, so a conversation unresolved since has no line. A comment shows its opening
words and links to its card on Conversation, as do a review and a resolve; none of them is rendered as Markdown. A
review and the comments published with it share a timestamp, which is how one person's successive reviews, one row in
`pull_reviews`, get a line each. A new event type needs its words in `pullEventVerb` or `stackEventEntry`. The page
folds the list to six lines behind "Show N older"; without JavaScript every line shows.

### Comments and their replies

A comment that isn't on code is a `comments` row, and a reply is a row whose `parent_id` names the first comment.
Conversations are one level deep: `CommentService.ReplyForPull` files a reply to a reply under the same first comment. A
reply is a comment in every other way, with the same notifications, email, webhook, mentions and activity event, and
like a comment it can be posted on a closed or merged pull request. Only the pull request pages offer replies; an
issue's comments never have a parent.

Deleting a comment that has replies keeps its row with an empty `body` and `deleted_at` set, and drops its mentions and
reactions, so the page can show "This comment was deleted." above them. Deleting any other comment removes the row, and
deleting the last reply under a deleted comment removes both. A deleted comment answers `404` to an edit or a second
delete, but its conversation still takes replies. Only `CommentStore.ListConversationsByPull` and `ListConversation`
return deleted rows; the list counts, `sort:comments`, the participants and the export skip them.

### Resolving a general comment

`POST …/pulls/{n}/comments/{id}/resolve` and `…/unresolve` resolve and reopen the conversation a comment or a review
summary starts, under the same rule as a thread: its first comment's author, the pull request's author and writers, in
any pull request state. `resolved_by_id`, `resolved_by_name` and `resolved_at` sit on the first comment, so the ID of a
reply answers `422`, and a conversation whose first comment was deleted can still be resolved. `resolve=true` with
`parent_id` replies and resolves at once.

It is a note for readers only. The merge box, `require_resolved_threads` and the unresolved counts read review threads,
so an unresolved general comment never blocks a merge.

### Review summaries

`pull_reviews` holds one row per reviewer, which their next review overwrites, and the merge box and the approval counts
need exactly that: the verdict that stands. A summary has to outlive it, because people reply to it. So
`PullReviewStore.Submit` stores a summary twice, in one transaction: in `pull_reviews.body`, and as a comment with
`review_id` and `review_state`, the verdict as it was submitted (`changes_requested` still, after a dismissal). A review
without a summary adds no comment.

The Conversation tab reads summaries from `comments` only. A comment is the summary a review stands on while its
`created_at` equals the review's `submitted_at` (`sameSummary` in the store). [Activity](#activity) has a line for every
standing review, with or without one, and for every summary. Being comments, summaries also count in the pull request
list and `sort:comments`. The export writes a standing summary with the review and an overwritten one with the comments.

A summary takes replies and its author can edit it, which also updates `pull_reviews.body` when it is the standing one.
Deleting it answers `422`. Submitting sends the review's notification and webhook and no comment ones. Mentions count
only in the summary of a Comment that left a standing verdict in place.

### Pending review

A reviewer can hold comments back and publish them with their verdict. `POST …/line_comments` with `pending=true` (form
value or JSON) adds the comment to the caller's pending review (`pull_pending_reviews`, one row per user per pull
request, `user_id` cascading), creating it. `PullLineCommentService.CreatePending` enforces the Review changes button's
rule: write access (`403`), an open pull request (`422`) and not a draft (`422`). `pending_review_id` marks a held
comment; `review_id` is set when it is published.

Every read takes the viewer: `PullLineCommentStore.ListByPull` and `GetByID`, `PullReviewThreadStore.ListByPull` and
`GetByID` return published comments plus the viewer's own pending ones, and a thread is visible only while it holds a
visible comment. Anonymous viewers (user ID zero) see published comments only. The by-id endpoints (edit, delete, apply,
batch apply, reply through `thread_id`, resolve, unresolve) go through `lineCommentOnURLPull` and `threadOnURLPull`, so
another user's pending comment, or a thread of only such comments, answers `404` exactly as a missing one does. The one
exception is `ThreadStore.ListAllByPull`, which `Reanchor` uses to keep every thread's anchor current and never returns
to a response. A pending comment can be edited and deleted by its author only; applying its suggestion and resolving a
thread of pending comments answer `422`.

`POST …/reviews` publishes the caller's pending comments with the verdict in one transaction (`PullReviewStore.Submit`):
the review is upserted, each comment takes its ID and loses `pending_review_id`, `created_at` becomes the publish time,
and the pending row goes. A Comment over a standing Approve or Request changes leaves the verdict and the comments take
the standing row's ID. A Comment's summary is optional when there are pending comments; Request changes still needs one.
The dialog's summary hint is a neutral note for Comment alone (Approve shows none); a submit rejected for an empty
required summary shows it in red, and Request changes shows its hint only then. On a closed or merged pull request only
Comment is accepted. `DELETE …/reviews/pending` discards the review, its comments, and threads left empty (`204`, also
when there is nothing to discard). Deleting an account deletes its pending reviews and their comments before the ghost
reassignment.

While a pending review exists the Review changes button reads "Finish review" with the count on every tab, whatever the
pull request's state.

## The side panel

`#diff-files-outline` has a Files and a Comments tab, both run by `static/pull-files.js`. The server renders the list
and the tree, with their comment counts. A thread's row carries `data-thread` (`open`, `pending` or `resolved`), its
path, lines, author and opening words (`threadRowAttrs`); the script builds the Comments tab from those rows and
recounts the badges after every swap, so an answer needs no fragment of the panel. "Find a file" shows past ten files.

The server renders the page unified with every file on screen, which is also the page without JavaScript, because the
split table holds no conversations until `diff-threads.js` moves them there. An inline script at the top of `#diff-root`
turns on Split and Single file before the first paint, unless `cz:diff-view` or `cz:pr-files:single` in `localStorage`
says otherwise. Single file is CSS: `[data-single]` hides every `.diff-file` but the `[data-active]` one, and a link to
a file or a conversation makes its file the active one.

The View menu holds the layout, full width, single file, wrapping, whitespace and "Fold comments". Full width
(`cz:pr-files:wide`) sets `data-wide` on `<html>` before the first paint and is offered from 1400px. It widens
`#diff-root` only: the toolbar keeps the header's width.

### Folding conversations

`static/thread-fold.js` puts a marker in the line-number cell of every line with a conversation; `threadFoldTemplates`
holds the markup it clones. Folding hides the thread's row, and "Fold comments" folds them all and is remembered as
`cz:pr-files:fold`. Opening a folded one wraps the content of the row's cell in a `popover="auto"` in the same cell,
rather than copying it, so ids stay unique, a reply draft survives closing, and `diff-threads.js` can move the row with
its card open. When an answer replaces the row, the card reopens on the new one, unless the answer resolved it.
Conversations with no line in the diff, in the `[data-file-threads]` tables, have no marker and never fold this way.

"N unresolved" and its arrows set the `#thread-{id}` hash, so stepping, the Comments tab and a shared link all open a
conversation the same way: between the lines, or as a card when comments are folded.

## Viewed files

A signed-in reader can tick "Viewed" on a file of the Files tab. `pull_file_views` holds one row per user, pull request
and path with the blob SHA the user ticked and the time; it cascades away with the user or the pull request, and rows
for paths that leave the diff stay and are ignored. `PUT` and `DELETE …/pulls/{n}/viewed_files` set and clear a mark
(see the [API reference](./api-reference.md)); the client sends the blob it rendered, so ticking a stale page marks the
content its reader saw and a later push still shows as changed. The key is `service.FileViewBlob`: the new side's blob,
or the old side's for a deleted file.

`service.FileViewStateOf` compares the stored blob with the file's current one: equal is viewed, different is changed,
none is unmarked. Only content is compared, so a rebase that leaves a file's blob alone keeps it viewed. Viewed files
load collapsed with the box ticked; changed ones load expanded with the "Changed since you viewed" pill and the box
unticked, and unticking expands the file. The file list shows "N of M viewed" (files with no blob, such as submodules,
are not counted), a progress bar, a tick per viewed file and a dot per changed one. Anonymous viewers see none of it.

## Hunk expanders

Hidden unchanged lines sit behind an expander row (`PullDiffExpandFragment`, `DiffExpander`). Each button shows its text
beside the chevron ("6 hidden lines", "20 more lines above", "20 more lines below") and keeps the longer `aria-label`.
After an "up" click the row left over carries `detached=1` and drops the hunk header, which would name a start line now
on screen. When a click leaves a gap small enough that one "all" button replaces the up/down pair, `fdir` carries the
clicked direction so the button keeps that direction's `data-focus-key` and `focus-restore.js` still lands on it.

## Looking names up

A click on a name in the Files tab shows where it is defined and used, on the side of the diff that has the line:
[code-navigation](./code-navigation.md). It also works in lines an expander added.

## Suggestions

A `suggestion` fence in a line comment renders as a diff of the line, or the whole range, it replaces. Writers see Apply
suggestion on a right-side suggestion of an open PR. Applying commits to the head branch through
`CodeService.ApplySuggestions` and records `applied_at`, `applied_sha` and `applied_by` on the comment (migration 119),
so a second apply gets `409`.

"Add to batch" is client-side state. "Commit suggestions" posts the ids to `POST …/pulls/{n}/suggestions/apply`, which
applies them in one commit, bottom-up per file so a replacement that changes the line count doesn't shift the next one.
Two suggestions whose lines overlap fail the whole batch with `422`, and nothing changes.

## `#N` in Descriptions and Comments

Issue, pull request and discussion descriptions, their comments and replies, and line comments link `#N` to the issue or
pull request with that number in the same repository. Handlers get their renderer from `Handler.bodyRenderer`, passing
every body on the page, so one page makes one lookup per list of bodies (`ProjectService.RefKinds`, at most 200 distinct
numbers) and the fragment returned after an edit links the same way as the page. A number that is both an issue and a
pull request links to the issue, as closing keywords read it. A number with neither, or with only a private issue the
viewer can't see, stays plain text, so the text gives nothing away. Code spans, code blocks and existing links are left
alone. Release notes, wiki pages, milestones, gists and the editor's Preview tab don't link numbers.

## Closing Issues

Closing keywords close issues when a PR merges into the default branch or when commits reach it by a push.

**Keywords:** `close`, `closes`, `closed`, `fix`, `fixes`, `fixed`, `resolve`, `resolves`, `resolved`, case-insensitive,
with an optional `:`, then whitespace and `#N` (an issue in the same repo) or `owner/repo#N`. One keyword per reference:
`Fixes #1, #2` closes only #1. `ParseClosingRefs` (`closing_keywords.go`) is the parser. `#N` always means an issue:
issues and PRs are numbered separately.

**Links:** creating a PR or editing its title or body re-reads the text, and the issues it names that the editor can
see, within their token's targets if it has any, become the PR's `keyword` links (`pull_issue_links.source`). Links made
by hand are `manual`, and linking a keyword-linked issue by hand makes it manual, so editing the text never removes it.
Cross-repo links show in both sidebars as `owner/repo#N`, to viewers who can read the other repo, with no picker toggle:
editing the PR text is how one goes away.

**On merge** into the default branch, `IssueCloser.CloseForPull` closes every linked issue, manual or keyword, and every
issue named in the merged commits' messages. Those are read with `ClosingRefsInMerge` before the merge writes, since a
fast-forward leaves nothing between base and head afterwards; squash commits don't carry them. A merge into any other
branch closes nothing.

**On push**, `IssueCloser.CloseForPush` runs after receive-pack over HTTP and SSH. Only a fast-forward of the default
branch by a user counts: creating the branch, force-pushing it and deploy-key pushes close nothing. Commits are read
oldest first. Server-side merges and web commits don't go through receive-pack and close nothing this way.

**Who may close:** the merger, the auto-merge arming user or the pusher, who must be able to write the issue's repo,
whose repo isn't archived, and whose token, if it is limited to some repos and orgs, covers that repo. Otherwise the
reference is skipped; the merge or push still succeeds. Auto-merge doesn't keep the arming token's targets, so it closes
with the user's full permissions.

**Once each:** each close is a transaction that locks the issue, records an `issue_events` row and closes it. Unique
indexes on `(issue_id, pull_id)` and `(issue_id, commit_sha)` for `closed` events mean a PR or a commit closes an issue
at most once, even after someone reopens it. A close fires the `issues` webhook (action `closed`), `issue_closed`
notifications and the `issue_closed` activity event, as a manual close does.

**Timeline:** the issue page interleaves `issue_events` with comments: "closed this in #34", "closed this in
acme/api#34", "closed this in `a1b2c3d`", and manual closes and reopens, which `UpdateIssue` records. The PR or commit
is left out for viewers who can't read the repo it came from.

## PRDiffResult Type

```go
type PRDiffResult struct {
    Files        []FileDiff
    TotalAdded   int
    TotalDeleted int
}
```

---

## Draft Pull Requests

A draft PR signals that the work is still in progress and is not yet ready for merge or review.

### State

A draft PR has `state = "open"` and `is_draft = true`. It shows as a Draft badge in the header and a Draft merge box;
there is no separate banner. It is separate from closed/merged PRs. Converting to ready changes `is_draft` to `false`
without touching `state`.

`draft_at` records when the PR was first marked as a draft. It is never cleared when converting to ready.

### PR List Filtering

The pulls list page (`/{owner}/{repo}/pulls`) filters by `?state=` query param:

| `?state=` | Shows                                      |
| --------- | ------------------------------------------ |
| `open`    | Open PRs with `is_draft = false` (default) |
| `draft`   | Open PRs with `is_draft = true`            |
| `closed`  | Closed PRs                                 |
| `merged`  | Merged PRs                                 |

### PR Detail Page

Overview runs the description, the merge box, then [Activity](#activity), newest first.

When `is_draft = true`:

- A grey "Draft" badge appears next to the PR title
- A yellow banner is shown: "This pull request is still a work in progress."
- All merge strategy buttons are hidden
- The "Review changes" button and dialog are hidden
- The muted "Draft" merge box offers "Ready for review" (calls `PATCH` with `{"is_draft":"false"}`); the banner only
  explains
- The "Close pull request" button stays in the merge box, the one place that closes a PR

An open, non-draft PR gets "Convert to draft" at the bottom of the Overview sidebar, for writers.

### API

**Mark PR as draft / convert to ready:**

```
PATCH /api/v1/repos/{owner}/{repo}/pulls/{number}
Content-Type: application/json

{"is_draft": true}   # mark as draft
{"is_draft": false}  # convert to ready for review
```

The `is_draft` and `state` fields are mutually exclusive in one request — handle them in separate calls.

**Merge block:**

Attempting `PATCH` with `state=merged` on a draft PR returns:

```
HTTP 422 Unprocessable Entity
cannot merge a draft pull request
```

Convert to ready first, then merge.

### Implementation

- Schema: `is_draft BOOLEAN NOT NULL DEFAULT FALSE`, `draft_at TIMESTAMPTZ` (migration 029)
- Store: `PullStore.SetDraft(ctx, id, isDraft)` — SQL uses `CASE WHEN $1 = TRUE THEN NOW() ELSE draft_at END` to
  preserve `draft_at` on convert-to-ready
- Service: `PullService.SetDraft(ctx, owner, repo, number, isDraft)` — guards against closed/merged PRs
- Handler: `UpdatePull` checks `is_draft` field before `state`; draft merge block runs before `CanMerge`

## Comparing before a pull request exists

`/pulls/new` shows what the pull request would hold: its commits (the latest 50), diffstat, diff and whether it merges
cleanly, from `CodeService.Compare`. Changing a branch picker fetches `/pulls/new/compare`, which swaps the summary and,
out of band, the changes. A fork's head is read in place through a storer that falls back to the fork's objects, so a
preview never copies objects into the base the way creating the pull request does. File diffs over 300 lines start
collapsed, and the preview stops rendering hunks after 3,000 lines in total.

A head or base branch the repository doesn't have (a stale link) is never compared: the picker lists it as
`name (missing)` and is marked `aria-invalid`, the error under that picker says "There's no branch name in …", focus
moves to it, and both submit buttons are off. Each blocked comparison is explained once, under the picker at fault or in
the summary: the buttons say only the action that fixes it ("Choose another base branch"), and "Comparing a → b" shows
only for a comparison that loaded. A rejected submit whose message the form already gives isn't repeated in an alert.
`PageNewPullSubmit` refuses it too, with `missingBranch` alone: the submit never runs Compare itself, because
`CreateFromHead` computes the one comparison. A branch listing that fails or comes back empty is not a missing branch:
the summary says "The branches couldn't be loaded." beside a Retry button that takes focus and re-runs the compare in
place, keeping the title and description, the buttons are off, and the submit re-renders with the same summary. A
repository with no branches shows a card that links to its home page, where a writer finds the push commands. The
preview draws no hunk expanders, because their endpoint belongs to a pull request that doesn't exist yet.

### The compare page

`GET /{owner}/{repo}/compare/{base}...{head}` (`PageCompare`) shows the same preview without a pull request form, to
anyone who can read the repository, signed in or not. `head` is a branch of the repository, or `owner/name:branch` of
another repository in its fork network (`service.SplitCompareHead`: the first `:` splits, since a ref name can't hold
one; `owner/name:` alone means that repository's default branch). Branch names may contain `/`. With no head the page
shows only the pickers.

The head repository must be readable by the viewer (`PullService.ResolveCompareHead`); no write access is needed, since
nothing is created and, as in the preview above, no object is copied into the base. A head repository the viewer can't
read, one that doesn't exist, and a missing branch on either side all answer `404` with the same sentence and echo
nothing, so a private fork's existence doesn't leak. A readable repository outside the fork network is `422` ("is not a
fork of"). The head picker lists the base and every network repository the viewer can read (`CompareHeadRepos`, capped
like the New pull request picker). **Create pull request** appears for a signed-in viewer who can write the head (any
signed-in reader when the head is the repository itself) and opens `/pulls/new` prefilled with `base`, `head` and
`head_repo`; otherwise one line says why. **Swap** mirrors the comparison: onto the head repository for a fork, or base
and head exchanged for a branch of the repository itself. A signed-out viewer sees "Sign in to open a pull request." in
place of the button.
