# Repository rules: tag protection and push rules

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent

Roadmap stream [10](../../docs/roadmap/streams/10-repo-rules.md). Docs to read first:
[git-transport](../../docs/git-transport.md#concurrent-ref-updates), [pr-merge](../../docs/pr-merge.md),
[git-lfs](../../docs/git-lfs.md), [settings-file](../../docs/settings-file.md).

| Branch            | Worktree                     | PR title                                     |
| ----------------- | ---------------------------- | -------------------------------------------- |
| `feat/repo-rules` | `.worktrees/feat+repo-rules` | `feat(repos): tag protection and push rules` |

**(Q1)** to **(Q5)** refer to the decisions at the end.

## Problem Statement

- **Any writer can move or delete a release tag.** `CheckPushCommand` returns early for anything outside `refs/heads/`,
  and the web and API tag delete check write access only. `git push -f origin v1.2.0` changes what everybody who pins
  `v1.2.0` gets.
- **Nothing stops a 500 MB video.** The only limits are per pack (`git.max_pack_bytes`) and per owner (quota). Once a
  file is in history it stays there.
- **A writer can change CI files on any branch.** CODEOWNERS acts at merge, but a push to a topic branch already runs
  the changed Workflow, with the repository's secrets.
- **A commit message convention can only be asked for.**

## Solution

A repository's settings get two sections after Branch protection:

- **Tag protection**: rules by tag pattern that say who may create a matching tag, and who may move or delete one.
- **Push rules**: one set for the repository, with a largest file size, protected paths and the people who may change
  them, and a commit message pattern.

Both hold for git over HTTP and SSH, the web, and the API, and refuse with a line that says what to fix.

## User Stories

1. As an administrator, I want only release managers to create `v*` tags.
2. As an administrator, I want a published tag never to move or disappear.
3. As an administrator, I want pushes with files over 50 MB refused, with a pointer to Git LFS.
4. As an administrator, I want only the platform team to change `.cloudzilla/**`.
5. As an administrator, I want every commit to follow our message convention.
6. As a pusher, I want the refusal to name the commit, the file and the limit.
7. As a contributor in the web editor, I want to know the rules before I fill in the form.
8. As an administrator, I want to copy these rules to another repository with the settings file.

## Implementation Decisions

### Tag rules (Q1, Q2)

- A rule has a pattern, matched like a branch rule's (`filepath.Match`, so `*` stops at `/`), and unique in the
  repository. **The first rule that matches applies**, oldest first, as for branch rules.
- **Create:** anyone with write access, or only the listed users and teams.
- **Move or delete:** nobody, or only the listed users and teams. Nobody is the default.
- **Let Workflows create matching tags:** off by default. The actions bot is a built-in user, which no list can name. It
  never covers a move or a delete, and the form shows it only while creation is restricted.
- **Let administrators bypass:** off by default, audited as `tag_protection.bypass`, like the branch rule's.
- A deploy key is on no list, as for branches. It may create a tag only where anyone with write access may.
- A move is any update of an existing tag, forwards or not. A list that deletions emptied stays closed.
- An annotated and a lightweight tag are treated alike.

### Push rules

One row per repository. Each rule is off until set.

- **Largest file size**, in bytes, 1 byte to 2 GiB. It counts a blob's uncompressed size. An LFS pointer is small, so it
  passes; LFS objects keep `lfs.max_object_bytes`.
- **Protected paths (Q3)**, up to 100 globs from `internal/glob` (`*` stops at `/`, `**` does not), checked with
  `glob.PathProblem`. Adding, changing, renaming or deleting a match, or changing its mode, is refused on **every**
  branch and tag, except for the listed users and teams. With no list, nobody may.
- **Commit message pattern (Q5)**, a Go regular expression of at most 500 characters that must match somewhere in the
  message. It is compiled with `(?m)`, so `^feat: .+$` accepts a message with a body.
- **Let administrators bypass:** off by default, audited as `push_rules.bypass`.

### What a push is judged on

- **Each commit once, when it enters the repository (Q4):** the commits the new value reaches and no branch or tag does
  (`gittransport.AddedCommits`). History from before a rule is never judged again.
- **`refs/pull/*` must not count as already here.** `AddedCommits` reads every ref today, so pushing a fork pull
  request's commits to a branch would add none. Give it `HidePullRefs`. The secret scan and the LFS pointer check use
  the same function and get stricter in the same way, which is wanted.
- **A commit's changes** are what differs from every parent, as in the secret scan's and the LFS check's walk, plus the
  paths every parent had and the commit lacks.
- **A merge commit that drops one side's change** to a protected path matches the other parent, so the rule above
  misses it. Where parents disagree on a protected path, compare with their merge base: taking the side that changed is
  allowed, anything else is a change by the merge's author. Without a single answer, refuse.
- **A tag of a tree or a blob** has no commit. Its files are checked for size.
- **The check fails closed**, unlike the secret scan: a repository error or passing the tree limits (`maxTreeVisits`,
  `maxTreePath`) refuses the ref. There is no time budget. Sizes come from object headers without reading content, and
  equal subtrees are skipped. The walk runs only when a rule needs it.
- **Order** in `PushVet.Check`: `refs/pull/`, branch rules, tag rules, push rules, LFS pointers, secrets. A push that a
  rule refuses must not file a secret alert as blocked.
- One push loads its rules once, in `Begin`.

### Every server-side path

| Path                                                         | Tag rules         | Size and paths                                    | Message pattern                  |
| ------------------------------------------------------------ | ----------------- | ------------------------------------------------- | -------------------------------- |
| `git push` over HTTP and SSH, deploy keys included           | Yes               | Yes                                               | Yes, except merge commits        |
| Workflow token (git and API)                                 | Yes, as the bot   | Yes; it is on no list                             | Yes, except merge commits        |
| Web editor: new, edit, rename, delete; upload                | —                 | Yes, to the branch or to a new one                | Yes                              |
| Profile README editor                                        | —                 | Yes, **and branch rules, which it skips today**   | Only a message the user typed    |
| Applied suggestions                                          | —                 | Yes                                               | No, the server's wording         |
| Update branch, resolving conflicts in the browser            | —                 | Yes, by the merge commit rule above               | No, merge commit                 |
| Merging a pull request from this repository                  | —                 | No, its commits were judged when pushed           | A squash title only              |
| Merging a pull request from a fork                           | —                 | Yes, against whoever merges                       | Incoming commits or squash title |
| Merging a Stack                                              | —                 | No, as for this repository                        | Each squash title                |
| Automatic restack                                            | —                 | No, it replays judged commits                     | No                               |
| Restack with answers from the browser                        | —                 | The answered files                                | No                               |
| Sync fork                                                    | —                 | Yes, by the fork's own rules                      | Yes, except merge commits        |
| Creating a branch on the web or API                          | —                 | Yes, on commits no branch or tag reaches          | Yes, the same commits            |
| Creating a tag on the web or API, or with a Release          | Create            | Yes, the same                                     | Yes, the same                    |
| Restoring a merged pull request's branch                     | —                 | No, its commits were judged when pushed           | No                               |
| Deleting a tag on the web or API                             | Delete            | —                                                 | —                                |
| Deleting a Release                                           | — (tag stays)     | —                                                 | —                                |
| Import, pull mirror sync, fork and template copies, seeding  | No                | No                                                | No                               |
| Wiki, gists                                                  | No                | No                                                | No                               |

- **Creating a branch or tag needs the check** because a refused push leaves its objects behind, and `from` takes a SHA.
  Without it, a refused commit could be given a branch through the API.
- **Import and mirrors** are exempt: their source is the authority, and a mirror takes no pushes. A fork or a template
  copy starts with no rules.
- **Fork pull requests** are judged in `mergePull` before the merge, on the pinned head: the commits no branch or tag
  here reaches, or the net diff from the merge base for a squash. Opening one copies its objects into the base anyway,
  so the size limit there keeps large files off branches, not off the disk.
- **Merge box:** a fork pull request that a rule would refuse shows a merge block naming it. Auto-merge leaves it open,
  and is judged as nobody: the head can change after it is turned on, so it uses neither the list nor the admin bypass.

### Refusals

One line, since git shows it as the ref's status. The web and API answer `422` with the same text, and
`IsRuleRefusal` covers it. A lookup that fails says only `internal error checking repository rules`, and is logged.

```
tag protected by rule "v*": you may not create it
tag protected by rule "v*": it can't be moved or deleted
file too large: assets/demo.mp4 in 1a2b3c4 is 148 MB, over this repository's limit of 50 MB; remove it from the commit or use Git LFS
protected path: .cloudzilla/workflows/ci.yml, changed in 1a2b3c4, matches ".cloudzilla/**"
commit message: 1a2b3c4 "wip" doesn't match this repository's pattern ^(feat|fix): .+
```

Paths and subjects come from the pusher: strip control characters and cut them to 200 characters. More than one offence
adds `and N more`.

### Web forms

- The editor and upload pages show the message pattern under the message field when there is one. A blank message is
  filled in as today and then judged, so the default can be refused.
- Editing a protected path you may not change is refused on submit and says so when the page opens. Unlike a protected
  branch, a new branch doesn't help, so the form doesn't offer one.
- The tag list hides Delete where a rule refuses the viewer.

### Data

Next free migration, 208 at the time of writing.

- `tag_protections`: repository, pattern, `restrict_creation`, `allow_workflows`, `allow_admin_bypass`, timestamps.
- `tag_protection_allowances`: rule, kind (`create` or `move`), user or team.
- `repo_push_rules`: repository (primary key), `max_file_bytes`, `protected_paths`, `commit_message_pattern`,
  `allow_admin_bypass`, timestamps.
- `repo_push_rule_allowances`: repository, user or team.

People are stored by id with a cascading foreign key, so a username rename (stream 09) needs nothing here. Name lookup
reuses `lookupAllowances`.

### API and access

- `GET`, `POST`, `PATCH`, `DELETE` under `/api/v1/repos/{owner}/{repo}/tag-protections`, and `GET`, `PUT` on
  `/api/v1/repos/{owner}/{repo}/push-rules`. Not under `/tags/`, where a later `/tags/{tag}` would clash as
  `branches/protections` does.
- All need `CanManage`, and are closed to OAuth tokens and Workflow tokens like branch protections.
- Audit: `tag_protection.create`, `.update`, `.delete`, `.bypass`, `push_rules.update`, `.bypass`.

### Settings file

The rules belong in it: they are repository policy, as branch rules are. Two new sections, `tag_rules` (matched by
pattern, at most 200) and `push_rules` (one object). `version` stays 1, since a missing section is left alone. An older
instance refuses a file that has them, as it does any unknown field. People who don't exist are left out with the
existing warning and never open a list.

## Out of Scope

- Rules for an organization or the instance, and an instance-wide file size limit
- Push rules per branch
- Required signatures on tags, author email rules, banned file names
- Telling a pusher every offence in one push

## Tickets

1. [Tag rules, enforced](./issues/01-tag-rules-enforced.md)
2. [Tag rules: API and settings](./issues/02-tag-rules-api-and-settings.md)
3. [Push rules on git push](./issues/03-push-rules-on-git-push.md)
4. [Push rules on web commits and merges](./issues/04-push-rules-on-web-commits-and-merges.md)
5. [Push rules: API and settings](./issues/05-push-rules-api-and-settings.md)
6. [Settings file](./issues/06-settings-file.md)
7. [Docs and end to end](./issues/07-docs-and-end-to-end.md)

## Decisions

Answered by the user on 2026-12-26; every recommendation was accepted.

1. **Tag rules have two lists.** Create is open to writers or a list; move and delete are closed to everybody or open to
   a list.
2. **A Workflow may create a protected tag** only where the rule's checkbox says so. It is off by default, and the form
   says that any writer who can run a Workflow can then create the tag.
3. **Protected paths apply on every branch.** Someone who isn't listed proposes such a change from a fork.
4. **Each commit is judged once, when it enters the repository.** For a fork pull request, whoever merges is judged.
5. **The message pattern covers what a person wrote**: pushed commits, web commits and squash titles, not merge commits
   or the server's wording. The profile README form lets the user type a message, so a typed one is judged there.
