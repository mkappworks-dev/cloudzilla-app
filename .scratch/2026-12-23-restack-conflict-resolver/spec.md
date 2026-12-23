# Resolve a restack conflict in the browser

Created: 2026-12-23
Category: enhancement
Status: needs-triage

Waiting for the maintainer to approve this spec and its mocks; no code before that. Builds on
[stacked pull requests](../2026-12-15-stacked-prs/spec.md) and the resolver in
[pr-merge](../../docs/pr-merge.md#resolving-conflicts-in-the-browser). Background: [stacked-prs](../../docs/stacked-prs.md),
[ADR 0012](../../docs/adr/0012-stacks-are-stored-and-restacked-by-the-server.md),
[ADR 0002](../../docs/adr/0002-instance-signs-server-made-commits.md).

Branch `feat/restack-conflict-resolver`, one pull request into `main`:
`feat(pulls): resolve restack conflicts in the browser`.

## Problem

A pull request marked Needs restack because of a file conflict can only be fixed on the author's machine. The browser
resolver can't be reused as it is: it saves a merge commit, and a merge commit in the branch makes every later restack
refuse.

## Solution

Needs restack gets a **Resolve conflicts** button. It opens the same editor, one commit of the pull request at a time.
**Continue** checks the answers and shows the next commit that needs a choice. When none is left, a review page says what
will happen, and **Restack branch** moves the branch once and restacks the pull requests above it.

Mocks (`make mockups`), each checked in light and dark at 1440, 820 and 390:

| Mock                                                       | Shows                                                    |
| ---------------------------------------------------------- | -------------------------------------------------------- |
| `pr.html#merge=stack-restack`                              | the button in the merge box                              |
| `pr.html#merge=stack-restack&restack=local`                | a conflict the page can't handle                         |
| `pr_conflicts.html#mode=restack`                           | commit 1 of 3; Continue, Back and Restack branch work    |
| `pr_conflicts.html#mode=restack&step=2&onto=stack`         | commit 2, on a pull request above another                |
| `pr_conflicts.html#mode=restack&step=review`               | the review page                                          |
| `pr_conflicts.html#mode=restack&step=review&plan=empty`    | a commit left out because nothing is left in it          |
| `pr_conflicts.html#mode=restack&step=review&plan=auto`     | nothing to choose                                        |
| `pr_conflicts.html#mode=restack&state=stale`               | a branch moved meanwhile                                 |
| `pr_conflicts.html#mode=restack&step=2&state=blocked`      | a later commit the page can't handle                     |
| `pr.html#merge=checks-pending&restack=done`                | the timeline entry afterwards                            |

## Decisions

### 1. Answers live in the page until the end

Every request sends all the answers so far, and the server replays from the start, in memory, as `TryRestack` does.
Nothing is written before Restack branch.

- Rejected, database rows: a table, an owner and a cleanup job for text that is useful for minutes.
- Rejected, unreferenced git objects: `gitgc` prunes them, and abandoned text would stay on disk until then.
- Cost accepted: a reload or a closed tab loses the answers. The browser's leave warning covers that.

### 2. If a branch moves, start again

The page pins three commits: the base branch's tip, the pull request's head, and the commit its own commits start after.
If any differs on Continue or Restack branch, the answer is `409` and the page offers **Start again from the latest**.
The branch itself moves by compare-and-swap, so a push that lands in the last moment also gives `409`. Answers aren't
carried over to the new state.

### 3. The sides are "This commit" and "Base"

Never "ours" or "theirs". "This commit" names the commit being replayed by its short SHA. "Base" is the pull request's
base branch, which is the branch below in a Stack and, say, `main` otherwise, so one word is right in both cases. From
the second commit on, the base side already holds the earlier ones and says so: `main + your commit 1`. This commit stays
where "Head" is in the merge resolver, so the wire values `head` and `base` keep their meaning.

### 4. Any flagged pull request, in a Stack or not

The page and endpoint go by `needs_restack`, not by stack position. The commits to replay start at
`stackBoundary(stack_base_sha, base tip)`, as `Restack` computes it, so a pull request whose Stack was dissolved works
the same way.

- The merge resolver and Update branch must refuse a flagged pull request. Today their endpoints refuse only
  `stack_position > 1`, so a direct request to a flagged one at the bottom adds the merge commit that blocks restacks.
- When one below in the Stack also needs a restack, there is no button: "Resolve #340 first". Its branch is about to be
  rewritten, so answers given now would be wasted.

### 5. A commit left empty is left out

If the answers leave a commit with no changes, it is dropped and the review page says so. A commit that was already empty
is kept, as a restack does today. If no commit would be left, Restack branch is refused with `422`: "Nothing would be
left of this pull request. Close it instead."

### 6. Which commits stop the page

Conflict detection is per file, so two edits far apart in one file count as a conflict, and once commit 1 is resolved
every later commit touching that file conflicts too. The page stops only at a commit that has something to choose.
Files that merge line by line are taken as merged and listed on the review page. When there is nothing to choose at all,
the page opens on the review.

"Commit 2 of 3" is the commit's place in the pull request. How many more will conflict isn't known until the earlier ones
are answered, so the page never promises a number.

Always ending on the review page costs one click for a single-commit pull request. It buys a clear moment before a branch
is rewritten, and a place to say what is left out and which approvals go stale.

### 7. Signing and authorship

- A replayed commit keeps its author and message, and the instance is the committer, as in any restack.
- The copy is signed only when the original was verified, **including when its content was changed by an answer**. The
  answer comes from a signed-in writer, which is what the instance already vouches for on a web edit. Leaving it unsigned
  would make the branch unmergeable where signatures are required, although every commit was verified.
- When the person resolving isn't the commit's author, commits they answered for get a `Co-authored-by:` trailer with
  their commit identity (`UserService.CommitAuthor`), so nobody's text appears only under someone else's name.

### 8. When the button shows

A writer sees it on an open, flagged pull request in a writable repository when a trial restack stops at a file conflict
the page can express, and `RewriteRefusal` and the default-branch rule allow the rewrite. It is worked out on each view,
not read from `restack_reason`. Otherwise the box says why and keeps the local steps: a branch rule, a merge commit in
the branch, or a conflict the editor can't show (symlink, submodule, file against directory, text over 1 MiB, more than
50 files). Such a conflict in a later commit shows up only when that commit is reached.

### 9. Restack branch

In order: the pins; `RewriteRefusal` and the default-branch rule (no admin bypass); the replay with the answers;
push protection on every edited file (`PushScanService.CheckWebContent`), because the scan after a web commit looks only
at the newest one; then the branch moves. After that it is an ordinary restack: `needs_restack` cleared, reviews moved
only if the diff is unchanged (it almost never is after a resolved conflict), `synchronize` and CI, and `cascade` for the
ones above. If the next one above conflicts, it is marked Needs restack and gets its own button.

The timeline says "daisy resolved conflicts in 2 commits and restacked 3 commits onto main". The `restacked` webhook is
unchanged.

## API

`POST /api/repos/{o}/{r}/pulls/{n}/restack/resolve`, `CanWrite`, token scope `repo:write`:

```json
{
  "base_sha": "…", "from_sha": "…", "head_sha": "…",
  "commits": [{ "sha": "4c1d9ab…", "resolutions": [{ "path": "a.go", "choice": "content", "content": "…" }] }],
  "apply": false
}
```

| Answer | When                                                                                                       |
| ------ | ---------------------------------------------------------------------------------------------------------- |
| `200`  | `apply: false`: the next commit to resolve, or the plan for the review page. `apply: true`: `{"head_sha"}` |
| `409`  | a pin no longer matches, or the pull request no longer needs a restack                                     |
| `422`  | a rule refuses, the answers don't match the conflicts, one can't be resolved here, or nothing is left      |

The body limit is the resolver's 64 MiB, for all commits together. The page stays at `/pulls/{n}/resolve-conflicts` and
picks its mode from `needs_restack`. It names no fork, because a flagged pull request's head is always in the same
repository; a merge box re-rendered here would still go through `hidePullHead`.

## Code

- `code_service_stack.go`: `replay` takes an optional resolver for a commit that conflicts, so `RestackBranch`,
  `TryRestack` and the preview share one loop.
- `code_service_conflicts.go`: split `pullConflictsAt` so the three commits (merge base, base, head) can be passed in, and
  reuse `classifyConflict` and `applyResolutions` unchanged.
- `stack_restack.go`: `StackService.PreviewResolve` and `ResolveRestack`; `restackOne`'s tail (record, reviews, event,
  push) is shared. `StackService` stays the only writer of the stack columns.
- `resolve-conflicts.js` and `pull_resolve_conflicts.templ`: a restack mode beside the merge mode, with the labels as data.
- No migration. `StackEventDetail` gains the number of resolved commits.
- Docs: `stacked-prs`, `pr-merge`, `api-reference`, `access-control`, `signed-commits`, and Needs restack in `GLOSSARY.md`.

## Tests

- One and three commits; a clean commit between two conflicting ones; a second commit that conflicts only because of the
  first answer; each conflict kind; line-merged files only.
- An empty commit dropped, an already empty one kept, all dropped refused.
- Either branch moved before Continue, before Restack branch and during it; no ref moves on any refusal or on Continue,
  and Continue writes no objects.
- A flagged bottom and a flagged pull request in no Stack replay only their own commits.
- Rules: force push blocked, push list, default branch, signatures required; admin bypass ignored.
- Signed only when the original was verified, answered or not; the trailer only for someone else's commit.
- The one above is restacked, or marked when it conflicts. Merge resolver and Update branch refuse a flagged one.
- A secret typed into the first of two commits is blocked.
- Page: mock and real page side by side at 1440, 820 and 390 in light and dark, on the seeded stack.

## Out of scope

- Keeping answers across a reload or a moved branch.
- Editing commit messages, reordering or squashing.
- Merging line by line in the server's own restack, which would avoid many of these conflicts. Worth its own spec.
- `cz` support, and the conflicts the merge resolver can't show either.

## Tickets, once approved

1. Replay with answers, preview and apply in the services.
2. The endpoint, its scope and the refusals on the merge resolver and Update branch (after 1).
3. Merge box button and notes, editor mode, review page, timeline entry (after 2).
4. Docs and glossary (after 3).

## Comments
