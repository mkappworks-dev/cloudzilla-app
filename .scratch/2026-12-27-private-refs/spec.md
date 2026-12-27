# Private branches, Stacks and pull requests

Created: 2026-12-27
Category: enhancement
Status: ready-for-agent

Roadmap stream [13](../../docs/roadmap/streams/13-private-refs.md). Docs to read first:
[git-transport](../../docs/git-transport.md), [access-control](../../docs/access-control.md),
[stacked-prs](../../docs/stacked-prs.md), [code-browser](../../docs/code-browser.md), [ci](../../docs/ci.md),
[repo-rules](../../docs/repo-rules.md), ADR 0001 (admin mode), 0012 (Stacks), 0013 (Workflow token), 0016 (API v1).

| Branch              | Worktree                       | PR title                                                       |
| ------------------- | ------------------------------ | -------------------------------------------------------------- |
| `feat/private-refs` | `.worktrees/feat+private-refs` | `feat(access): invite-only branches, stacks and pull requests` |

**(Q1)** to **(Q12)** and **(D1)** to **(D12)** refer to the decisions at the end.

## Problem Statement

- **Work can't be shown to some readers and not others.** Whoever can read a repository reads every branch. A security
  fix in a public repository is public from its first push, before anyone can install it.
- **Hiding a branch's name would not hide its code.** The server hands out any stored commit by SHA:
  - `resolveRef` accepts any SHA in the object store, and the commit page and `.patch` don't even go through it;
  - go-git's upload-pack never compares what a client wants with what was advertised, over HTTP and SSH alike.
- **Pull requests have no visibility of their own.** Issues have (`issueVisibleTo`); pull requests beside them in
  search, milestones, boards and autolinks are shown to every reader.

## Solution

A writer creates a **private branch** and invites people to it. Only they and the repository's administrators see the
branch, its commits, its pull requests, its Stack and its Runs. For everybody else the repository answers as if none of
it existed. Merging into a visible branch publishes the merged commits, after an explicit confirmation.

## User Stories

1. As a writer, I want to prepare a security fix that only the people I invite can see.
2. As an invited person, I want the ordinary pages, review tools, CI and git for a private branch.
3. As a writer, I want a branch I build on a private one to stay private without another step.
4. As a merger, I want to be told what becomes visible, and to whom, before I merge.
5. As an administrator, I want to see, manage and clean up every private branch in my repository.
6. As a repository reader, I want links and lists to behave normally, with no errors about things I can't see.
7. As a maintainer of a later stream, I want one obvious way to read Git data that can't forget this rule.

## Implementation Decisions

### Terms

For `GLOSSARY.md`:

- **Private branch**: a branch that only its Invite list and the repository's administrators can see.
- **Invite list**: the accounts invited to one or more Private branches of a Repository. Branches built on a Private
  branch share its list. The person who made its first branch is the list's **creator**.
- **Reveal**: making a hidden merged or closed Pull request visible.
- **Publish**: putting private commits on a visible branch, by a merge or by making the list visible.

"Visible" is the opposite of private for a branch. "Public" stays the word for repositories.

### Who sees what (Q1, Q2, D1, D4)

- **Seeing a list** needs read access to the repository **and** one of: being on the list, being its creator, or
  `CanManage`. Admin mode counts through `CanManage`, so a superadmin outside it sees nothing extra (ADR 0001).
- An invite reveals and nothing else. Pushing and merging need write access, and branch rules, tag rules and push rules
  apply unchanged.
- Only accounts that can read the repository at that moment can be invited (`ReadsOrdinarily`). Not teams, and not the
  actions bot.
- **Managing a list** (invite, remove, make visible, reveal): `CanManage`, or its creator while they have write access.
- **Losing repository access** leaves the invite in place, asleep: the list shows "no access to this repository", and
  it works again when access returns (Q9). Group sync, SCIM, teams and collaborators need no change.
- Rows hold account ids, so a username change needs nothing. A deleted account's invites go with it, and a list whose
  creator is gone is managed by administrators.
- A deploy key sees visible branches only. A personal access token sees what its owner sees, within its scopes.

### Data

Next free migration, 215 at the time of writing.

- `invite_lists`: repository, `created_by` (null when the account is deleted), `created_at`.
- `invite_list_members`: list, user, `invited_by`, `created_at`.
- `private_branches`: repository, name, list, `created_by`, `created_at`, `deleted_at`. One live row per name. A row is
  written **before** its ref and removed if the ref can't be written, so a failure hides too much, never too little.
- `pull_requests.head_list_id`, `base_list_id`: null when that side is visible. They outlive the branch, which is what
  keeps a merged pull request hidden (Q7, D10).
- `pull_earlier_heads`: the heads a push replaced, written by the server from this migration on. A review also stores
  the head it was made on, but the client sends that SHA, so it can't open a commit.
- `workflow_runs.list_id`, `secret_scan_locations.list_id`, `secret_scan_events.list_id`.
- `repositories.private_refs_since`: set by the first private branch and never cleared. It turns on **strict commits**.

A repository that never had a private branch has a null `private_refs_since`, and every check below returns at once.

### The read check: `RefView`

`internal/service/ref_view.go`. This is the interface streams 14, 31, 32 and 33 use.

```go
// What one viewer may see of one repository's Git data. The zero value sees nothing.
type RefView struct{ /* unexported */ }

func (s *RefAccessService) View(ctx context.Context, repo *model.Repository, viewerID *int64) (RefView, error)
func (s *RefAccessService) PublicView(ctx context.Context, repo *model.Repository) (RefView, error)

func FullView(repo *model.Repository) RefView
func FullViewOf(owner, name string) RefView // for a caller that has only the names

func (v RefView) SeesBranch(name string) bool
func (v RefView) SeesCommit(ctx context.Context, sha plumbing.Hash) (bool, error)
func (v RefView) SeesPull(p *model.PullRequest) bool
```

- **Every `CodeService` method that reads Git data takes a `RefView` in place of `owner, repoName`.** A caller that
  forgets it doesn't compile. A handler gets one with the repository, from the same helpers that call `CanRead`.
- `View` doesn't replace `CanRead`; it is asked after it.
- `PublicView` is what a plain reader sees. Everything that builds something shared uses it: the index, statistics,
  webhooks, mirrors, forks and `uses:` from another repository.
- A repository opened through a view has its storer wrapped, so every ref read and write leaves hidden branches out. Only a commit
  named by its SHA needs its own check.
- `FullView` is for the server acting on refs it has already authorized: merges, restacks, gc, backup. Each use is one
  grep away, and none may feed a response.
- A failed lookup is an error and the request fails. It never falls back to a wider view.
- A hidden branch, a missing one and a hidden SHA all return `ErrRefNotFound`.

### Which commits can be opened (Q10)

In a strict repository, a viewer who isn't a manager can open a commit only if one of these holds it:

- a branch they see, or any tag;
- a pull request they see: its current head, `refs/pull/N/head`, and the base, head and earlier heads recorded for it.
  Without these, the diff of a squash-merged pull request would break.

Everything else is not found, commits left behind by a force-push included. A manager opens any stored commit, as today.

The walk is the one `reachableCommit` does, newest commits first from the visible tips, with answers cached by
repository, tips and SHA. A commit asked for by branch or tag name needs no walk.

### Git transport

**Fetch.** One storer wrapper replaces `HidePullRefs` in both transports. It leaves out hidden branches from the
advertisement, for receive-pack too, and refuses a want the view doesn't see. Haves are filtered as well: a client that
claims a hidden commit would otherwise get a pack that shows the server knows it.

**Fetching over HTTPS from a public repository.** Git asks for the refs without credentials first, and sends them only
after a `401`. A public repository answers that request, so an invited person sees no private branch and no hint. A `401`
would break every anonymous clone. SSH works, and so does `http.<url>.proactiveAuth basic` (Git 2.46). The docs say so,
the clone menu shows it to somebody who sees a private branch, and `cz` sets it when it clones. A push always
authenticates.

**Push**, in `PushVet.Check`, before the branch rules. A commit is **private** when a private branch holds it and
nothing in the public view does.

| The pushed ref would hold private commits, and it is | Result (Q6)                                                                   |
| ---------------------------------------------------- | ----------------------------------------------------------------------------- |
| a private branch on the same list                    | Accepted                                                                      |
| a new branch, all private commits from one list      | Accepted, becomes private on that list; the push output says so               |
| a new branch, private commits from two lists         | Refused                                                                       |
| an existing visible branch, or on another list       | Refused, with a pointer to a pull request                                     |
| a tag                                                | Refused                                                                       |

- **Naming what you can't see is refused.** A client can push a ref to a commit it never sent, or send a commit whose
  tree names a hidden object. The connectivity check accepts any stored object today. In a strict repository, an object
  a non-manager's push names but doesn't contain has to be reachable from what the pusher sees; otherwise it answers
  `missing necessary objects`, as for an object the server doesn't have. A delta base has the same rule.
- **`git push -o private`** makes the new branches of that push private from the start, over HTTP and SSH (Q5). go-git
  knows the `push-options` capability but neither announces nor reads it, so `gittransport` adds it to the receive-pack
  advertisement and reads the option lines between the commands and the pack, with a limit on their number and size.
  - The pusher becomes the creator. New branches where one contains the other share a list; the rest get one each.
  - A new branch that holds private commits joins their list, with or without the option.
  - On a private branch the option changes nothing. On an existing visible branch or a tag, that ref is refused with a
    pointer to Make private.
  - A deploy key and a Workflow token can't use it, because neither can be a list's creator.
  - An option the server doesn't know is ignored, and the push output says so.
- **A hidden name** answers `this name isn't available` (D5), for the same name and for `a` against `a/b`. Deleting a
  hidden branch answers as deleting one that doesn't exist.
- The same guard runs as a `RefCheck` on every server-side move: creating a branch or tag on the web, the API or with a
  Release, web commits to a new branch, restoring a branch, and opening a pull request, whose head or base may be a
  SHA.

### Creating, sharing and making visible (Q5, Q8, D2, D9, D10)

- **New branch** gets a Private switch on the web, `private: true` on `POST …/branches`, and
  `cz branch create --private`. It needs write access. The branch exists and is private before the first push.
- **Or on the first push**, with `git push -o private` ([Git transport](#git-transport)).
- **Make private** on an existing branch, by a manager, or by a writer who pushed or created it. The dialog says that
  people who fetched it keep their copy. Branches of the Stack above contain its commits, so they go with it, and it
  names other visible branches that also hold them. Feed entries for the branch and its pull requests are deleted.
- The default branch can't be private, a private branch can't become the default, and a pull mirror can't have one.
- **One list for everything built on it.** Inviting someone shows them every branch on the list, and the dialog names
  those branches.
- **Make visible** acts on the whole list: its branches, open pull requests and their Runs. Merged and closed pull
  requests stay hidden until each is revealed.
- **Deleting** a private branch keeps its pull requests hidden. Restoring it makes it private again on the same list.
- An invited person gets a notification with a link. Removing someone takes effect on their next request.

### Pull requests and Stacks (Q3, D3)

- A pull request is hidden while `head_list_id` or `base_list_id` is set. Seeing it needs both lists where both are set.
- `pullVisibleTo(p, u)` in `internal/store/pull_store.go` is the SQL form, beside `issueVisibleTo`. `Pull.Get` and every
  other lookup by number takes the viewer.
- A hidden number answers exactly what an unused one does: the web page, every tab, fragment and API route, and `cz`.
- People who can't see it can't be asked to review, assigned or auto-requested by CODEOWNERS, and are left out of the
  pickers. If a rule needs a code owner's approval and none is invited, the merge box says that an owner has to be
  invited.
- **A Stack shows only the members the viewer sees.** A private Child on a visible pull request is possible: the reader
  sees no Stack, or a shorter one. Joining, closing, merging and restacking keep working on the real chain. Errors shown
  to someone who can't see a member don't name it.
- Merging a visible member restacks a hidden Child as today, without a word about it to the merger.

### Merging (Q4)

- **The dialog** of a merge that publishes says who will be able to read the result, and lists the commits. For a squash
  it says that the default message names them. A checkbox has to be ticked.
- **The API** needs `publish_private: true`, else `409` with the reason. `cz pr merge` needs `--publish`.
- **Auto-merge** asks when it is turned on, and stores the answer. A Stack asks once for all its members.
- Anyone who may merge today may confirm. The server checks the flag in `mergePull`, not the form.
- The pull request stays hidden afterwards (Q7). **Reveal** on its page opens it to everyone, after a warning that the
  whole conversation is shown. Closing keywords close issues as today; the issue's timeline names the pull request only
  to those who see it.

### CI (Q11)

- A Run of a private branch, and a Run of a hidden pull request, are visible to those who see that branch or pull
  request. That covers the list, its filters, the Run page, logs, log search, artifacts, `cz run` and the API.
- **A Job's tokens** see the public view plus the list of their own Run. A Job of a visible branch can't fetch a private
  one. Checkout fetches the bare SHA, so it goes through the want check.
- Commit statuses are shown for a commit the viewer sees. `ListRecentSHAs` and the Actions status list follow the same
  rule.
- Caches of a private ref are listed only to those who see it. Their scoping by ref already keeps other refs out.
- A deployment from a private branch is shown to those who see it. An environment reviewer who isn't invited can't
  review it, and the waiting Run says so to those who do see it.
- Required checks work as they do now.
- A Package published by a private branch's Run follows its Linked Repository, as every Package does. The docs say so.

### Every read path

| Path                                                    | How it is covered                                                          |
| ------------------------------------------------------- | -------------------------------------------------------------------------- |
| Clone and fetch, HTTP and SSH                           | Wrapper: advertisement, wants, haves                                       |
| Tree, blob, raw, blame, history, archive, palette files | `RefView`                                                                  |
| Commit page, `.patch`, `.diff`                          | `RefView`, through `resolveRef`, which they skip today                     |
| Compare, page and API, forks included                   | A `RefView` for each repository                                            |
| Branches page, pickers, "newest branch ahead", counts   | `RefView`                                                                  |
| Edit conflict (`GetBlobByHash`)                         | The blob must be in the branch's own history                               |
| `/api/v1` branches, commits, contents, compare          | `RefView`                                                                  |
| Pull request page, tabs, fragments, API, `cz pr`        | Lookup by number with the viewer                                           |
| Reactions by comment id                                 | The comment's pull request must be visible                                 |
| Stacks                                                  | Members filtered                                                           |
| `#N` autolinks, linked issues, issue timeline           | `pullVisibleTo`; a hidden number stays plain text                          |
| Milestones, boards, card picker, bulk actions           | `pullVisibleTo`; a hidden card is blanked like a private issue's           |
| Pull request search, suggestions, participants          | `pullVisibleTo`                                                            |
| My pull requests, attention, home, open counts          | `pullVisibleTo`                                                            |
| Code search, languages, dependencies                    | Default branch only, which can't be private                                |
| Pulse, contributors, heatmap                            | Counts from the public view; a commit counts once it is published          |
| Activity feed, public profile                           | Off: no event is recorded                                                  |
| Notifications, email, digest                            | `canSeeSubject` and `inboxVisible` learn pull requests and Runs            |
| Webhooks, repository and organization                   | Off, and the settings card says so                                         |
| Push mirrors                                            | Off; a private branch is neither pushed, named, nor deleted on the remote  |
| Forks and template copies                               | Built from the public view's objects, no longer a copy of the directory    |
| Runs, logs, artifacts, statuses, caches, deployments    | See [CI](#ci-q11)                                                          |
| `uses:` from another repository                         | `PublicView`                                                               |
| Secret-scan alerts                                      | Locations on a list the writer sees; an alert with none is not found       |
| Settings page, branch rules, settings file, mirrors     | Managers only today, who see everything                                    |
| Audit log, page and API                                 | No branch name in private entries, rule bypasses included                  |
| Admin repository and organization pages                 | They name no branch or pull request; open counts use the public view       |
| Account export                                          | Rows the person can still see                                              |
| Releases and tags                                       | Can't hold private commits; the form's picker uses `RefView`               |
| Backup, `cz-admin gc`                                   | Everything, for the operator                                               |
| Wiki, gists, discussions                                | Separate repositories or no refs                                           |

### Secret scanning (D7)

Push protection runs unchanged. A location is stored with the list of the ref it was found on. An alert is shown to a
writer who sees one of its locations, and only those locations. When a merge or "make visible" publishes the commit, its
locations lose the list. Managers are notified as today.

### Webhooks, mirrors, forks and feed (Q12)

- A merge into a visible branch sends the ordinary `push` event for that branch. It sends no `pull_request` event.
- "Make visible" sends `create` for each branch, and queues mirrors.
- A mirror that overwrites deletes remote branches the repository lacks. A private branch counts as present there, so
  making a mirrored branch private leaves the remote's copy alone, and the dialog says that the copy exists.
- `copyDir` copies unreachable objects and `refs/pull/*` as well. In a strict repository a fork copies only the objects
  that visible branches and tags reach, and the LFS links their files name.

### Audit (D8)

`private_branch.create`, `.invite`, `.uninvite`, `.make_private`, `.make_visible`, `.merge` and `pull.reveal`. The
metadata holds the list id and the account, never the branch name. The dialog that manages a list shows its id to
administrators, so an entry can be matched to it.

### API

All new and additive (ADR 0016):

- `POST …/branches`: `private`. `GET …/branches`: `private` and `invite_list_id` on branches the caller sees.
- `GET …/invite-lists`, `GET …/invite-lists/{id}`, `PUT` and `DELETE …/invite-lists/{id}/members/{username}`,
  `POST …/invite-lists/{id}/make-visible`.
- `POST …/branches/make-private`, `POST …/pulls/{number}/reveal`, and `publish_private` on merge and auto-merge.
- Pull requests carry `private`.
- Managing lists is closed to OAuth tokens and Workflow tokens, like branch protections. An unknown and a hidden list
  both answer `404`.

## Accepted costs

- **LFS objects are found by content hash.** A reader who knows the SHA-256 of a large file on a private branch can
  download it. The hash is only in the hidden pointer file and in the file itself, and git-lfs uploads an object before
  the branch exists, so the server can't tell whose it is.
- **An attachment** in a hidden conversation is protected by its unguessable address and repository access, as in a
  private issue today.
- **A gap in the numbers** of issues, Runs and alerts shows that something is hidden (Q3).
- **A taken name** shows that a hidden branch has it (D5). So does a visible branch that can't be deleted because a
  hidden pull request uses it: the refusal says that a pull request does, not which.
- **Links to old commits** break for non-managers once a repository is strict (Q10).
- **What someone fetched, they keep.**

## Testing

- **Leak test** in `internal/router`, in the style of `TestRepoPageRoutes_PrivateRepo_LooksLikeMissingRepo`: it walks
  **every** route under a repository, and the instance-wide lists, for a repository holding a private branch, pull
  request, Stack, Run and alert. Viewers: signed out, a reader, and a writer who isn't invited. No response may hold any
  of the marker strings (branch name, title, commit subject, file content, SHA), and each hidden address must answer
  byte for byte as an unused one. A new route without an entry fails the test.
- **Positive twin:** an invited reader and a manager see each of them, so the test can't pass on an empty page.
- **Git:** native git over HTTP and SSH, for each row of the push table, wants by SHA, and a hand-made pack that names a
  hidden commit, tree and delta base.
- **Speed:** a commit by SHA, a fetch and a push on a 100,000-commit repository, strict and not, before and after.

## Out of Scope

- Inviting teams, or accounts without access to the repository
- Write access by invite
- Private tags, Releases, issues' own invite lists, and private branches in a wiki
- A webhook or mirror opt-in for private branches
- A list with two levels, such as view and manage

## Tickets

1. [Mocks](./issues/01-mocks.md)
2. [Invite lists and the read check](./issues/02-invite-lists-and-ref-view.md)
3. [Reading code](./issues/03-reading-code.md)
4. [Git fetch and push](./issues/04-git-fetch-and-push.md)
5. [Pull requests and Stacks](./issues/05-pull-requests-and-stacks.md)
6. [Lists, search and references](./issues/06-lists-search-and-references.md)
7. [Create, invite, make visible](./issues/07-create-invite-make-visible.md)
8. [Merge and reveal](./issues/08-merge-and-reveal.md)
9. [Notifications, feed, webhooks, mirrors, forks](./issues/09-notifications-and-outgoing.md)
10. [CI](./issues/10-ci.md)
11. [Secret alerts, statistics, audit, export](./issues/11-alerts-statistics-audit.md)
12. [`cz`](./issues/12-cz.md)
13. [Leak test, docs and end to end](./issues/13-leak-test-and-docs.md)

## Decisions

Answered by the user on 2026-12-27; every recommendation was accepted. The layout was chosen from mocks: the Invite
list opens in a dialog, and the branch rows' actions move into a More menu on every screen size.

1. **Who sees a private branch:** the creator, the people invited, and everyone who can manage the repository. The page
   says so.
2. **An invite only reveals.** It goes to accounts that can read the repository; pushing still needs the writer role.
3. **A hidden pull request answers an ordinary 404**, as a private issue does.
4. **A merge that publishes is confirmed by whoever merges**, with a flag on the API and `cz`, and it is audited.
5. **Created private first, then pushed to, or pushed with `git push -o private`.** The push option was added the same
   day at the user's request. An existing branch can be made private with a warning. No reserved name.
6. **A new branch that holds private commits becomes private.** Pushing them to a visible branch or a tag is refused.
7. **A merged pull request stays hidden** until the creator or an administrator reveals it.
8. **One shared Invite list** for a private branch and everything built on it.
9. **Lost repository access puts an invite to sleep.** It isn't removed.
10. **Strict commits** from a repository's first private branch on; other repositories don't change.
11. **CI runs on private branches**, and Runs are as visible as the branch.
12. **Webhooks, push mirrors, forks and the activity feed leave private branches out.**

Smaller defaults, listed to the user and accepted the same day:

1. Writers create private branches. The list's creator manages it with administrators, while they can write. Accounts
   only, not teams.
2. The default branch can't be private. Pull mirrors can't have private branches.
3. A pull request is hidden if its head or its base is private.
4. Deploy keys see visible branches only; personal access tokens see what their owner sees.
5. A taken hidden name answers "this name isn't available".
6. Counts and lists leave hidden pull requests out; statistics count a commit once it is published.
7. A secret alert on a private branch is for people who see the branch and can write.
8. The audit log leaves branch names out.
9. Making a list visible leaves its merged and closed pull requests hidden.
10. A deleted private branch keeps its pull requests hidden, and is restored as private.
11. Invited people are notified. Removing someone hides everything at once.
12. Account export leaves out what the person can no longer see.
