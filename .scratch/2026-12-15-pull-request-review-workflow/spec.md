# Pull request review workflow: in-browser conflict resolution and cross-fork compare

Created: 2026-12-15
Category: enhancement
Status: done

Source: wave 10 re-score, "Feature gaps" 1 (browser conflict resolver) and 6 (cross-fork compare) in
[audit.md](../2026-11-06-uiux-desktop-9.5/audit.md). Earlier mock work: [pr-review-flow](../2026-11-06-pr-review-flow/).
Docs to read first: [pr-merge](../../docs/pr-merge.md) ("Conflict detection", "Pull requests from a fork", "The PR
page's merge box", "Comparing before a pull request exists"), [code-browser](../../docs/code-browser.md),
[git-transport](../../docs/git-transport.md), [api-reference](../../docs/api-reference.md). Vocabulary: the "Code
review" and "Repositories" sections of [GLOSSARY.md](../../GLOSSARY.md). Mocks (already in the branch):
[pr_conflicts.html](../../mockups/pr_conflicts.html), [compare.html](../../mockups/compare.html), the conflict box in
[pr.html](../../mockups/pr.html) and the link in [pull_new.html](../../mockups/pull_new.html).

| Branch                          | Worktree                                  | PR title                                                                    |
| ------------------------------- | ----------------------------------------- | --------------------------------------------------------------------------- |
| `feat/pull-request-review-workflow` | `.worktrees/feat+pull-request-review-workflow` | `feat(pulls): resolve conflicts in the browser and compare across forks` |

One PR for every ticket below. Each ticket is one or more commits on the branch; tick its criteria and set
`Status: done` in the commit that finishes it.

## Problem Statement

A pull request that conflicts with its base is a dead end in the browser. The merge box lists the conflicting paths and
then four `git` commands to run on a machine: a reviewer on a phone, an author without a checkout, or a maintainer who
only wants to take the base's side of one lockfile can do nothing. Meanwhile the one comparison a maintainer actually
wants before accepting work, "what would that fork's branch add to mine?", needs a pull request that nobody has opened:
New pull request lists only the forks the viewer can _write_, so a contributor's public fork is invisible to it, and
there is no page to compare without creating something.

## Solution

**Resolve conflicts.** A writer on a same-repository pull request with conflicts gets a **Resolve conflicts** button in
the merge box. It opens a page that lists each conflicting file. For a text file edited on both sides it shows every
conflicting hunk with the head's lines and the base's lines side by side, each with Accept head, Accept base and Accept
both, and an "Edit the whole file" escape. A binary file, or one changed on one side and deleted on the other, is a
choice between the two sides. When every file is resolved, **Commit merge** writes one merge commit on the head branch
(parents: head, then base), exactly the commit Update branch writes for a clean merge. Nothing reaches the base until
the pull request is merged. A page rendered against a moved head or base refuses to commit and offers to start again.
Conflicts the page can't express (a file against a directory, a submodule or symlink, a file over 1 MiB) and every fork
pull request keep today's command-line steps.

**Compare across forks.** `/{owner}/{repo}/compare/{base}...{headOwner}/{headName}:{headBranch}` is a read-only page
that previews what a head branch adds to a base branch: commits, diffstat, diff and whether it merges cleanly. The head
may be any repository of the base's fork network the viewer can read, with no write access needed. It creates and
copies nothing. A viewer who can write the head sees **Create pull request**, which opens New pull request prefilled;
everyone else sees why not. The same comparison is in the JSON API.

### Decisions settled with the maintainer, 2026-12-15

- **Same-repository pull requests only.** A fork pull request's head is in another repository and
  [pr-merge](../../docs/pr-merge.md) says nothing writes to the fork. The resolver doesn't change that: a fork pull
  request keeps the command steps plus a sentence saying why.
- **A read-only compare page** is the cross-fork gap to close. The New pull request head picker is unchanged (still
  writable forks only), and comparing across unrelated repositories stays "not offered".
- One PR for the whole feature (a stream).

## User Stories

1. As a writer on a pull request with conflicts, I want a Resolve conflicts button in the merge box, so that I don't
   need a checkout.
2. As a writer, I want to see each conflicting file with its conflicting hunks, the head's lines beside the base's, so
   that I can tell what each side did.
3. As a writer, I want to accept the head's lines, the base's lines or both for one hunk, so that the common cases take
   one click.
4. As a writer, I want to edit the whole merged file by hand, so that a resolution that is neither side's is possible.
5. As a writer, I want a file whose edits don't overlap to arrive already merged and say so, so that I only decide what
   is really in dispute.
6. As a writer, I want to undo a choice on a hunk, so that a misclick isn't final.
7. As a writer, I want a binary file, or a file one side deleted, to be a plain choice between the two versions, so
   that I can resolve every kind of conflict the merge box reports.
8. As a writer, I want a count of resolved files and a Commit merge button that stays off until every file is
   resolved, so that I know when I'm done.
9. As a writer, I want one merge commit on the head branch with a message I can edit, so that history reads like
   Update branch's.
10. As a writer, I want the page to refuse to commit when the head or base moved while I worked, and offer to start
    again from the latest, so that I never commit a resolution to content I didn't see.
11. As a writer, I want the branch's protection rules, quota and archived or mirror state to apply as for any web
    commit, so that the resolver is not a way around them.
12. As a reader, I want the resolver hidden from me, and the merge box's lock line unchanged, so that I'm not offered
    what I can't do.
13. As a writer on a fork pull request, I want the merge box to say the head is in a fork and keep the command steps,
    so that I know why there is no button.
14. As a writer whose conflict the page can't express (a file against a directory, a submodule, a symlink, a file over
    1 MiB), I want the command steps and a sentence naming the file, so that I'm not left guessing.
15. As a pull request author, I want CI and webhooks to fire on the resolution commit like on any push, so that the
    checks run again.
16. As a script author, I want the same resolution as a JSON call, so that tooling can resolve a conflict.
17. As a maintainer, I want to open a page comparing a base branch with any fork's branch in the network, so that I can
    see what a contributor did before a pull request exists.
18. As a maintainer, I want that page to need only read access to the fork, so that I can compare a fork I can't write.
19. As a viewer, I want to pick the head repository from the forks I can read, so that I don't have to type a URL.
20. As a viewer, I want a link that names both repositories and branches, so that I can share the comparison.
21. As a viewer who can write the head, I want Create pull request on that page, so that I can go straight to opening
    it.
22. As a viewer who can't write the head, I want the page to say why there is no Create button, so that I'm not left
    confused.
23. As a viewer, I want a head repository I can't read, or that doesn't exist, to look the same as a missing page, so
    that private forks stay private.
24. As a viewer, I want a repository outside the fork network refused with a sentence, so that I know the comparison is
    unsupported rather than broken.
25. As a viewer, I want a Swap button, so that I can see the comparison the other way round.
26. As a fork owner, I want a Compare link on my fork's "ahead of, behind the parent" strip, so that I can see what
    I'd send upstream.
27. As an API user, I want `GET /api/repos/{o}/{r}/compare/{base}...{owner}/{name}:{branch}` to accept a fork head, so
    that tooling can do the same.

## Implementation Decisions

### Conflict resolver

- **Detection is unchanged.** `mergeFilesDetailed` still calls a path a conflict when both sides changed it, even if the
  edits don't overlap, which is stricter than `git merge`. The resolver needs a **line-level three-way merge** only to
  produce hunks: a conflicting text file is merged line by line; regions only one side changed are merged silently, and
  only overlapping regions become hunks. A file with no overlapping region comes out "Merged automatically" and is
  already resolved. Making detection line-level (so such a pull request stops reporting a conflict) is a follow-up, not
  part of this work, but ticket 01 records the gap in `docs/pr-merge.md`.
- **Kinds the page resolves:** text changed on both sides (hunks); changed on one side and deleted on the other (keep
  or delete); binary changed on both (pick a side); a mode-only difference (pick a side). **Kinds it refuses:** a file
  against a directory (`pathsUnderFile`), a submodule or symlink on either side, a text file over 1 MiB, more than 50
  conflicting files. Refusals fall back to the command steps and name the cause. A file is binary when its first 8000
  bytes hold a NUL, as in `git`.
- **Service.** `CodeService.PullConflicts(ctx, owner, repo, base, head)` returns the list of `ConflictFile`
  (path, kind, hunks with context, head and base blob SHAs and sizes) plus the base and head tips it read. `ResolvePullConflicts` takes those two tips, a message, and one resolution per conflicting path (`head`, `base`, `delete`, or
  `content`), builds the merged tree through `buildTree` and writes the commit the way `UpdatePullBranch` does: parents
  head then base, author the caller, `gitref.Move` on the head branch against the pinned head tip (`ErrRefMoved`),
  `RefCheck` before the move. The merge base is `findMergeBase`; the three sides are the same blobs the detection saw.
- **Staleness.** The page carries the head and base tips it rendered; the POST returns `409` when either has moved,
  and `422` when the submitted path set isn't exactly the conflict set recomputed at those tips, or a `content`
  resolution is over 1 MiB. The server never trusts the client's hunk bookkeeping: the client sends final file content.
- **Handler and permissions.** `POST /api/repos/{o}/{r}/pulls/{n}/resolve-conflicts` (JSON; an HTMX caller gets `204`
  and the toast-and-reload of [pr-merge](../../docs/pr-merge.md#merge-flow)). Same gates as `UpdatePullBranch`:
  `contentWritableRepoJSON`, `repo:write` on a token, an open pull request, not `CrossRepo`, then `pushCheck` for the
  head branch and `PushService.AfterWebCommit`. Unlike Update branch it is allowed on a draft: conflicts on a draft are
  ordinary. The page is `GET /{owner}/{repo}/pulls/{n}/resolve-conflicts`, `PagePullResolveConflicts` in
  `pull_resolve_page_handler.go`, readable only by those who may commit.
- **UI.** Layout A of [pr_conflicts.html](../../mockups/pr_conflicts.html): a file list at the left, one file's editor
  at the right, a sticky progress and Commit merge bar, the message below. The mock also carries layout B (every file
  stacked, `#layout=stack`); A is chosen because a 13-file conflict needs a list to move through and mark off. Hunk
  state lives in Alpine; the server renders the files and hunks. Keyboard: every hunk button is a button, the file
  list is a nav of links.
- **Merge box.** `MergeabilityBoxData` gains `CanResolveConflicts` (writer, same-repository, open, content-writable,
  and every conflict expressible) and `ResolveConflictsNote` (the fork sentence, or the refusal cause). The command
  steps stay below the button for everyone.

### Cross-fork compare

- **Route.** `GET /{owner}/{repo}/compare/*` with the wildcard `{base}...{head}`; `head` is `owner/name:branch`, or a
  bare `branch` for the same repository. `:` can't appear in a Git ref name, so the first `:` splits the head and
  `owner/name` is read up to it; a base or head branch with `/` is fine. `…/compare` with no wildcard shows the form on
  the default branch. The JSON route `/api/repos/{o}/{r}/compare/*` already exists for the same repository and is
  extended with the same syntax.
- **Access.** `CanRead` on the base (the usual 404) and on the head repository; a head the viewer can't read, a head
  that doesn't exist, and a missing branch all answer the page's "That head repository or branch isn't available to
  you." with the same status, so a private fork's existence doesn't leak. A head outside the base's fork network
  (`ForkRootID` differs) is `422` with its own sentence.
- **Preview.** One component with New pull request's `PullCompareFragment`: `CodeService.Compare` already reads a fork
  head in place through `fallbackStorer` without copying objects, with the same limits (latest 50 commits, files over
  300 lines collapsed, 3,000 hunk lines). The page adds a head-repository picker listing every network repository the
  viewer can read (`PullService.CompareHeadRepos`, capped like `HeadRepoChoices`) and the base repository, and a Swap
  link to the mirrored URL when the viewer can read both.
- **Create pull request** appears only for a signed-in viewer who can write the head (a head in this repository needs only read access, as New pull request does) and `CanRead` on the base, and links
  `/pulls/new?base=…&head_repo=…&head=…`. Otherwise one line says opening a pull request needs write access to the head.
- **Entry points.** The fork home page's "ahead of, behind" strip, and a link in New pull request's Compare box
  ("Compare without opening a pull request").

### Docs and vocabulary

`docs/pr-merge.md` gets a "Resolving conflicts in the browser" section and the compare route; `docs/api-reference.md`
the two endpoints; `docs/code-browser.md` the compare page's ref parsing if it lands in `CodeService`. `GLOSSARY.md`
gains **Conflict resolution** (the merge commit a writer makes on a Pull request's head branch to settle its conflicts)
and **Compare** (a read-only preview of what a head branch would add to a base branch, possibly in another fork), under
"Code review".

## Testing Decisions

- The line-level merge is a pure function: table tests for non-overlapping edits, overlapping edits, identical edits,
  adjacent edits, insertion at start and end, a missing final newline, CRLF files and an empty file.
- `ResolvePullConflicts` is tested on go-git repositories the way `code_service_merge_test.go` does: the commit's
  parents and tree, a stale head (`ErrRefMoved`), a moved base, a wrong path set, and that a refusal moves no ref.
  After a resolution `Mergeability` reports no conflicts and the merge strategies succeed.
- Handler tests follow `pull_merge_box_actions_test.go`: 401, 403 for a reader, 422 for a fork pull request, a closed
  pull request and a refused kind, 409 on a moved tip, `204` for HTMX.
- The compare page follows `pull_fork_page_test.go`: a reader sees the comparison of a public fork, a private fork and
  a missing branch answer identically, a non-network repository is `422`, and no object is copied into the base
  (assert the base's object store is unchanged).
- Visual checks of every new or changed page at 1440 in light and dark, on a throwaway server, with the mock beside it.

## Out of Scope

- Resolving a fork pull request's conflicts, or any write to a fork.
- Line-level conflict _detection_ (the box keeps reporting a same-path edit as a conflict).
- Comparing repositories outside one fork network, and a base-repository picker.
- Resolving during a rebase merge, per-commit resolution, and three-pane (base, head, result) editing.
- Resolving conflicts in a merge-queue, in Update branch's own flow, or in `cz` (the JSON call is enough for now).
- Widening New pull request's head picker to forks the viewer can only read.
