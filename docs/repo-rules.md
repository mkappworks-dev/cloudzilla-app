# Repository rules

Two kinds of rule beside branch protection, in **Settings → Tag protection** and **Settings → Push rules**. Both hold
for git over HTTP and SSH, the web and the API. Branch rules are in
[git-transport](./git-transport.md#concurrent-ref-updates) and [pr-merge](./pr-merge.md); the routes are in
[api-reference](./api-reference.md#tag-protections).

Only someone with `CanManage` reads or changes the rules. The JSON routes take a signed-in session, as branch
protections do; no token scope admits them. Every change is in the audit log, push rules with their old and new values.
Both kinds travel in the [settings file](./settings-file.md).

## Tag rules

A rule has a pattern, unique in the repository, matched with `filepath.Match`: `*` stops at a slash. **The first rule
that matches a tag applies**, oldest first.

- **Create:** anyone with write access, or only the listed users and teams.
- **Move or delete:** nobody, or only the listed users and teams. A move is any update of an existing tag, forwards or
  not.
- **Let Workflows create matching tags:** off by default, and only of use while creation is restricted. The actions bot
  is on no list, and this never lets it move or delete a tag. Anyone who can change and run a Workflow can create the
  tag through it.
- **Let repository admins bypass this rule:** off by default. Each use is audited as `tag_protection.bypass`.

A deploy key is on no list. A list that lost its people, because the accounts or teams were deleted, stays closed.
Deleting a Release leaves its tag, so it needs no rule.

## Push rules

One set per repository. Each rule is off until it is set.

- **Largest file size**, up to 2 GB, on a file's uncompressed size. Moving or copying a file that a parent commit
  already has isn't adding it. A Git LFS pointer is small and passes; `lfs.max_object_bytes` limits the object behind
  it.
- **Protected paths**, up to 100 globs from the repository root, where `*` stops at a slash and `**` doesn't. Adding,
  changing, renaming or deleting a match, or changing its mode, is refused on **every** branch and tag, except for the
  listed users and teams. With an empty list nobody may.
- **Commit message pattern**, a Go regular expression of at most 500 characters, that must match somewhere in the
  message. `^` and `$` match at line ends, so `^feat: .+$` accepts a message with a body. A trailing space counts. Merge
  commits and messages the server words itself are not judged. Of a squash only the title is, since the default message
  lists the squashed commits' subjects. A pattern that needs a line of the body refuses every squash.
- **Let repository admins bypass these rules:** off by default. Each use is audited as `push_rules.bypass`.

Somebody who isn't listed proposes a change to a protected path from a fork, and somebody listed merges it.

### What is judged

**Each commit once, when it enters the repository:** the commits the new value reaches and no branch or tag does
(`gittransport.AddedCommits`). A rule never judges history from before it. Commits that only `refs/pull/*` reaches count
as new, so a fork's commits can't skip the rules by way of a pull request.

A commit's changes are what differs from every parent, plus the paths every parent had and it lacks. Where the parents
of a merge disagree on a protected path, taking the side that changed since their merge base is allowed. Anything else
is a change by the merge's author, and so is a case without one merge base.

A file, symlink or submodule entry that names a folder's tree is refused as a malformed commit. Git never writes one,
and readers that ignore the entry's kind would show what is inside it.

A tag of a tree or a blob has no commit, so only its file sizes are judged.

### Every server-side path

| Path                                                   | Tag rules       | Size and paths                                                 | Message pattern                  |
| ------------------------------------------------------ | --------------- | -------------------------------------------------------------- | -------------------------------- |
| `git push` over HTTP and SSH, deploy keys included     | Yes             | Yes                                                            | Yes, except merge commits        |
| Workflow token, git and API                            | Yes, as the bot | Yes                                                            | Yes, except merge commits        |
| New, edit, rename, delete and upload on the web        | —               | Yes, to the branch or a new one                                | Yes                              |
| Profile README editor                                  | —               | Yes                                                            | Only a message the user typed    |
| Applied suggestions                                    | —               | Yes                                                            | No                               |
| Update branch, resolving conflicts in the browser      | —               | Yes, as a merge commit                                         | No                               |
| Merging a pull request from this repository            | —               | Only commits no branch or tag has                              | The same, and a squash title     |
| Merging a pull request from a fork                     | —               | Yes, against whoever merges                                    | Incoming commits or squash title |
| Merging a Stack                                        | —               | No, judged when pushed                                         | Each squash title                |
| Landing from a [merge queue](./merge-queue.md)         | —               | As the merge of the same pull request, when it joins and lands | The same                         |
| Automatic restack                                      | —               | No, it replays judged commits                                  | No                               |
| Restack with answers from the browser                  | —               | The answered files                                             | No                               |
| Reverting a pull request or a commit                   | —               | Yes, to the new branch                                         | No                               |
| Cherry-picking a commit                                | —               | Yes, to the new branch                                         | Yes                              |
| Sync fork                                              | —               | Yes, by the fork's own rules                                   | Yes, except merge commits        |
| Creating a branch on the web or API                    | —               | Yes, on commits no branch or tag has                           | Yes, the same commits            |
| Creating a tag on the web or API, or with a Release    | Create          | Yes, the same                                                  | Yes, the same                    |
| Restoring a merged pull request's branch               | —               | Only a head that was no branch                                 | The same                         |
| Deleting a tag on the web or API                       | Delete          | —                                                              | —                                |
| Import, mirror sync, fork and template copies, seeding | No              | No                                                             | No                               |
| Wiki, gists                                            | No              | No                                                             | No                               |

A fork and a template copy start with no rules.

**[Edits by maintainers](./pr-merge.md#edits-by-maintainers) follow the fork's rules.** The maintainer is judged as a
writer who is on no list. The base's rules judge the commits when the pull request is merged.

**Auto-merge is judged as nobody,** also when it adds to a merge queue. The head can change after someone turned it on,
so it uses neither the list nor the admin bypass. A pull request that needs either is merged by hand; turning auto-merge
on for it answers `422`.

**The head of an older pull request need not be a branch.** A new pull request [needs one](./pr-merge.md#head-and-base).
So a merge still judges whatever no branch or tag holds, a commit left behind by a refused push included.

A squash is judged on its net change, so a file that a fork added and took back doesn't block it.

## Where it runs

`PushVetService.Begin` loads the rules once per push. `PushRuleCheck.Prepare` lists the new commits before the first ref
moves, deletes included, so renaming a branch in one push brings in nothing new. Then `PushVet.Check` judges each ref,
after the branch rules and before the LFS pointer check and the secret scan. So a push that a rule refuses files no
secret alert. The web and API paths run `PushRuleService.RefCheck` after the commit is written and before the branch
moves. `mergePull` runs `CheckMerge` on the pinned head.

**The check fails closed**, unlike the secret scan. A repository error, or a tree too large to walk, refuses the ref,
and there is no time budget. Sizes come from object headers, and a subtree equal to a parent's is skipped. A first push
of a long history costs one walk of it: about 38 seconds for 100,000 commits with every rule on. A push of one commit to
that repository takes about 35 milliseconds.

## Refusals

One line, since git shows it as the ref's status. The web and API answer `422` with the same text.

```
tag protected by rule "v*": you may not create it
tag protected by rule "v*": you may not move or delete it
tag protected by rule "v*": it can't be moved or deleted
file too large: assets/demo.mp4 in 1a2b3c4 is 148 MB, over this repository's limit of 50 MB; remove it from the commit or use Git LFS
protected path: .cloudzilla/workflows/ci.yml, changed in 1a2b3c4, matches ".cloudzilla/**"
commit message: 1a2b3c4 "wip" doesn't match this repository's pattern ^(feat|fix): .+
```

A lookup that fails says `internal error checking repository rules` and is logged.

## Accepted costs

- **A refused push leaves its objects on disk** until they are pruned, as any refused ref does. They are on no branch or
  tag, and creating one from them runs the rules again.
- **Opening a pull request from a fork copies its objects** into the base repository. So the size limit keeps a large
  file off branches, not off the disk.
- **A submodule entry can name a tree that only a later push brings.** One is refused where a pattern's part before any
  wildcard lies inside it, such as `.cloudzilla` for `.cloudzilla/**`. Elsewhere the first push can't tell, and the
  second doesn't touch the entry.
- **A pusher hears about the first offence**, with a count of further ones of that kind in the commit where there is
  one.

## Not supported

Rules for an organization or the instance, push rules per branch, required signatures on tags, author email rules and
banned file names.
