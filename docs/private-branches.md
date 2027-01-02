# Private branches

A **private branch** is visible only to the people on its **Invite list** and to the repository's administrators, in a
public or a private repository. Its commits, pull requests, [Stack](./stacked-prs.md) and
[Runs](./ci.md#private-branches) follow it. For everybody else the repository answers as if none of them existed. Why it
is built this way is in [ADR 0020](./adr/0020-private-branches-share-the-repository-behind-a-required-view.md).

## Who sees one

Someone sees a private branch when they can read the repository **and** are one of these:

- on its Invite list, or the list's creator;
- someone who can manage the repository. A superadmin counts only in [admin mode](./access-control.md#admin-mode).

An invite shows the branch and gives no other right. Pushing and merging still need the writer role, and branch rules,
tag rules and push rules apply unchanged.

- **Who can be invited.** Accounts that can read the repository when they are invited. Teams can't be.
- **Losing access** to the repository puts an invite to sleep. The list says so, and it works again when access returns.
- **One list for branches built on each other.** Inviting someone shows them every branch on the list, and the dialog
  names those branches.
- **Who manages a list.** Administrators, and its creator while they can write to the repository. Only an administrator
  removes someone who wrote a pull request on the list or created one of its branches: they would lose their own work.
- **In an archived repository** nobody can invite, make visible or reveal. Administrators can still remove people.
- **Tokens.** A personal access token sees what its owner sees. A deploy key sees visible branches only. A Job sees
  those and the branches on its own Run's list. OAuth apps and Workflow tokens can't manage a list.

## Making one

- **New branch** on the Branches page has a **Private** switch. The API takes `private=true`, and `cz` has
  `cz branch create --private`.
- **On the first push**: `git push -o private origin fix/login`. It makes the new branches of that push private. On a
  private branch the option changes nothing; for an existing visible branch or a tag, that ref is refused.
- **On top of a private branch**, a new branch joins its list by itself.
- **Make private** in a branch's **More** menu hides an existing one with the branches above it. Those are the branches
  with an open pull request into it, and so on upwards. A branch goes along only if the pull request's author has pushed
  to it. See [who may](#who-may-make-one-private). Whoever fetched it keeps their copy. `cz` has
  `cz branch make-private`.

The default branch can't be private, nor can a private branch become the default one, and a pull mirror can't have a
private branch.

### Who may make one private

An administrator can make any branch private except the default one. Any other writer can when all of this holds for the
branch and for each branch that goes with it:

- **Nobody else pushed it** since it was created. A commit made on the web is a push, and so are **Update branch** and a
  Stack restack.
- **Nobody else uses it.** No pull request that somebody else wrote is on it or into it, in any state but merged from
  it. It also shares no commits with a visible branch that somebody else pushed.
- **No branch rule matches it.**

A new private branch of a writer is held to the last rule too, however it is made. It is also refused while somebody
else's open pull request uses its name. Restoring a private branch on its own list is not.

`branch_pushers` holds the one person who pushed a branch and the commit they left it at. A missing row, or one with
another commit, counts as somebody else's push. So a merged pull request and an import leave the branch to
administrators, and so does having been created before the upgrade to v0.14.0. Deleting and pushing the branch again
starts over. `InviteListService.PlanPrivate` checks all of it, for the dialog and again under the lock that **Make
private** holds.

**Make visible** shows every branch on the list with its open pull requests and their Runs. A merged or closed pull
request stays hidden until somebody who manages the list chooses **Reveal** on its page. `cz` has
`cz branch make-visible` and `cz pr reveal` ([cli](./cli.md#private-branches)).

Deleting a private branch keeps its pull requests hidden, and restoring it makes it private again on the same list. Its
name is free, but its pull requests stay with their people:

- While one of them is open, pushing its commits again or **Restore branch** brings the branch back on its list. A new
  private branch of that name is refused, because the people on the list would see it. Someone who can't see the pull
  request is told `this name isn't available`.
- A closed one can't be reopened while a private branch with another list has the name.

## Fetching over HTTPS

SSH needs nothing special. Over HTTPS, Git first asks for the branches without a login and sends one only after a `401`.
A **public** repository answers that first request, so an invited person gets no private branch and no hint. Tell Git to
log in at once (Git 2.46 or newer):

```bash
git config http.https://git.example.com/.proactiveAuth basic
```

Every fetch from that host in the clone then needs a login. `cz repo clone` sets it when you see a private branch
([cli](./cli.md#private-branches)). A private repository asks for a login anyway.

## Pushing

A commit is private when a private branch holds it and nothing that everybody sees does. `PushVet.Check` decides before
the branch rules:

| The pushed ref would hold private commits, and it is                                                                                 | Result                                        |
| ------------------------------------------------------------------------------------------------------------------------------------ | --------------------------------------------- |
| a private branch on the same list                                                                                                    | Accepted                                      |
| a new branch, all private commits from one list                                                                                      | Accepted, and it becomes private on that list |
| a new branch, private commits from two lists, unless exactly one of them has them all or an open pull request of its name says which | Refused                                       |
| a visible branch, or one on another list                                                                                             | Refused: open a pull request                  |
| a tag                                                                                                                                | Refused                                       |

- **A name taken by a hidden branch** answers `this name isn't available`, also for `a/b` when `a` is hidden.
- **Naming what you can't see** is refused. A push that names an object it doesn't contain, and that the pusher can't
  reach, gets `missing necessary objects`, like an object the server doesn't have.
- The same rules run for every ref the server moves:
  - a branch or tag made on the web, by the API or with a release
  - a web commit to a new branch
  - a restored branch
  - a pull request

## Merging

A merge that shows private commits to more people asks first, says who will see them and lists them. The API needs
`publish_private=true` and `cz pr merge` needs `--publish`. See [pr-merge](./pr-merge.md).

A [merge queue](./merge-queue.md#private-branches) asks the same when somebody adds the pull request. To others, its
entry is "A private pull request" and its place. Making a branch private takes its pull requests out of their queue. A
[Stack](./merge-queue.md#private-branches) joins only when everybody who sees its top pull request sees all below it.

**Known limit:** when the pull request below it in a [Stack](./stacked-prs.md) is merged or closed, a visible pull
request can move onto a private branch. Its author then loses access to it unless they are on the branch's Invite list.
An administrator can invite them, and they see it again.

## Reverting and cherry-picking

- **A cherry-pick of a private commit** makes a private branch on the commit's Invite list, though the copy is a new
  commit. `decideMove` asks which lists hold the picked commit. It refuses when the copy would belong to two lists.
- **A cherry-pick never shows a commit to more people.** The server refuses it unless everybody who will see the new
  branch can see the commit itself. This matters for a commit that no branch holds any more.
- **A revert on a private branch** holds that branch's commits, so its new branch joins the same list. Once all the
  branch's commits are public, the new branch is public too.
- **A public revert of a pull request that stays private after its merge** doesn't name the pull request. The title, the
  description and the branch name come from the merged commit, which people on the base branch already see.

A commit or pull request that the caller can't see answers like a missing one. See
[pr-merge](./pr-merge.md#reverting-and-cherry-picking).

## Strict commits

A repository's first private branch sets `repositories.private_refs_since`, which is never cleared. From then on,
someone who doesn't manage the repository can open a commit only when one of these holds it:

- a branch they see, or a tag;
- a pull request they see: its head now, `refs/pull/N/head`, `refs/queue/N`, and the base and heads recorded for it.

Anything else is not found, such as a commit left behind by a force-push. The first pull request
[deleted](./deleting.md#pull-requests) starts the same rule, by `repositories.strict_commits_since`: a column of its
own, because `private_refs_since` also decides what the audit log masks. A repository that had neither isn't affected.

The first old commit opened by its SHA walks the default branch's history, which takes seconds on 100,000 commits. The
answer stays in memory and grows with each push, so later ones take under 0.1 s. Fetching and pushing cost the same as
in any other repository.

## Audit actions

Each entry names the list by its number (`invite_list_id`), never the branch.

| Action                        | When                                                         |
| ----------------------------- | ------------------------------------------------------------ |
| `private_branch.create`       | A branch was created as private                              |
| `private_branch.make_private` | A visible branch became private                              |
| `private_branch.make_visible` | A list's branches became visible                             |
| `private_branch.invite`       | Someone was invited (`username`)                             |
| `private_branch.uninvite`     | Someone was removed (`username`)                             |
| `private_branch.merge`        | A merge showed private commits to more people                |
| `pull.reveal`                 | A merged or closed pull request was revealed (`pull_number`) |

## `RefView`

`internal/service/ref_view.go` holds the one read check. New code that reads Git data, pull requests or Runs goes
through it.

```go
refs, err := h.Services.RefAccess.View(ctx, repo, viewerID) // after CanRead, which it doesn't replace
```

| Call                                              | Use it for                                                                                                                                                                                            |
| ------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `RefAccess.View(ctx, repo, viewerID)`             | One viewer. `nil` is a signed-out visitor or a deploy key                                                                                                                                             |
| `RefAccess.PublicView(ctx, repo)`                 | Anything built once and shown to many: an index, statistics, a mirror, a webhook                                                                                                                      |
| `RefAccess.JobView(ctx, repo, token)`             | The token a Job's runner fetches with                                                                                                                                                                 |
| `HeadGrant.TransportView(ctx, fork, userID)`      | Git over HTTP and SSH. Somebody who can't read a private fork sees only the branches that [edits by maintainers](./pr-merge.md#edits-by-maintainers) opened to them, and `HEAD` points to one of them |
| `FullView(repo)`, `FullViewOf(owner, name)`       | The server's own work on refs it has already authorized. **It must not feed a response**                                                                                                              |
| `SeesBranch`, `SeesCommit`, `SeesPull`, `SeesRun` | Asking about one thing                                                                                                                                                                                |
| `CreatingPrivate(list)`                           | Creating a branch that is private from the start; `0` makes a list of its own                                                                                                                         |
| `Merging(userID, consent)`                        | A merge by a person, with their answer about publishing                                                                                                                                               |

- **The zero value sees nothing**, and every `CodeService` method that reads Git data takes a view, so a caller that
  forgets it doesn't compile.
- **A failed lookup is an error.** It never becomes a wider view.
- **A private branch is never opened by [edits by maintainers](./pr-merge.md#edits-by-maintainers)**, and a private base
  branch's commits are never copied into a fork.
- **Hidden and missing are the same error**, `ErrRefNotFound`, and must stay the same response.
- A repository opened through a view leaves hidden branches out of every listing by itself. Only a commit named by its
  SHA needs `SeesCommit`.

Store queries have the rule in SQL, because a page can't be filtered after it was cut:

| Fragment                          | File                                   | Rows                                         |
| --------------------------------- | -------------------------------------- | -------------------------------------------- |
| `pullVisibleTo(p, user)`          | `internal/store/pull_store.go`         | Pull requests, across repositories           |
| `seenBy(p, n)` with a `PullSight` | `internal/store/pull_store.go`         | Pull requests of one repository, from a view |
| `listsOpenTo`                     | `internal/store/pull_store.go`         | Rows that carry a `list_id`, such as Runs    |
| `inSight`                         | `internal/store/secret_alert_store.go` | Secret locations and events                  |

`TestPrivateBranch_NoRouteLeaksIt` (`internal/router/private_leak_test.go`) walks every route as a signed-out visitor, a
reader and a writer who isn't invited. The answer for a hidden thing must be byte for byte the one for a missing thing.
It fails for a route parameter it doesn't know, so a new kind of address needs an entry in `fill`.

## Every read path

| Path                                                                                                      | What covers it                                                                                                                         |
| --------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------- |
| Clone and fetch, HTTP and SSH                                                                             | The view's storer: advertised refs, wants and haves                                                                                    |
| Tree, blob, raw, blame, history, archive, commit and its note, `.patch`, `.diff`, compare, expanded lines | `RefView`                                                                                                                              |
| Code navigation                                                                                           | `RefView` on each lookup and search; results outside the commit are dropped ([code-navigation](./code-navigation.md#private-branches)) |
| Branches page, pickers, `/api/v1` branches, commits, contents                                             | `RefView`                                                                                                                              |
| Edit conflict                                                                                             | The blob must be in the branch's own history                                                                                           |
| Pull request page, tabs, fragments, API, reactions                                                        | Lookup by number or comment, with the viewer                                                                                           |
| Stacks                                                                                                    | Members the viewer doesn't see are left out                                                                                            |
| Merge queue page and API                                                                                  | `RefView`; an entry with a hidden pull request shows its place only. Activity leaves out the name of a hidden queue branch             |
| `#N` links, linked issues, issue timeline                                                                 | `pullVisibleTo`; a hidden number stays plain text                                                                                      |
| Milestones, search, suggestions, home, attention, open counts                                             | `pullVisibleTo`                                                                                                                        |
| Project boards                                                                                            | `pullVisibleTo`; a hidden card is blank, like a private issue's                                                                        |
| Code search, languages, dependencies                                                                      | The default branch only. Changing it rebuilds them, and each index run removes what the branch no longer has                           |
| Pulse, contributors, heatmap                                                                              | Counted when a commit is published                                                                                                     |
| Activity feed, public profile                                                                             | No event is recorded, and Make private deletes those of the branch                                                                     |
| Notifications, email, digest                                                                              | Checked when sent and on every read ([notifications](./notifications.md))                                                              |
| Webhooks, push mirrors                                                                                    | Nothing is sent, and a stored delivery isn't sent again ([webhooks](./webhooks.md), [repo-mirrors](./repo-mirrors.md))                 |
| Forks and template copies                                                                                 | Built from what everybody sees                                                                                                         |
| Runs, logs, artifacts, statuses, caches, deployments                                                      | [ci](./ci.md#private-branches)                                                                                                         |
| `uses:` from another repository                                                                           | `PublicView`                                                                                                                           |
| Secret alerts                                                                                             | Locations on a list the writer sees ([secret-scanning](./secret-scanning.md))                                                          |
| Audit log                                                                                                 | Says `(private branch)` instead of the name ([access-control](./access-control.md#audit-log-api))                                      |
| Account export                                                                                            | Only what the person can still see                                                                                                     |
| Releases and tags                                                                                         | They can't hold private commits                                                                                                        |
| Settings, branch rules, settings file                                                                     | Managers only, who see everything                                                                                                      |
| Backup, `cz-admin gc`                                                                                     | Everything, for the operator                                                                                                           |
| Wiki, gists, discussions                                                                                  | No branches                                                                                                                            |

## What it doesn't hide

- **That something is hidden.** Issue, pull request, Run and alert numbers have gaps, and a taken name can't be used. A
  visible branch that a hidden pull request uses can't be deleted, and the refusal says that a pull request uses it, not
  which.
- **Git notes.** The commit page hides the note of a hidden commit. But whoever can read the repository can fetch
  `refs/notes/commits`, which holds every note and the SHA of its commit.
- **Large files by their hash.** Someone who can read the repository and knows the SHA-256 of a [Git LFS](./git-lfs.md)
  file can download it. The hash is only in the hidden pointer file and in the file itself.
- **Images in a conversation.** They are protected by their unguessable address and by access to the repository, as in a
  private issue.
- **What was fetched.** Making a branch private or removing someone doesn't reach their clone.
- **Packages** that a private branch's Run publishes are as visible as their repository.
- **An audit log entry can hide too much.** A name that was once private stays masked when a visible branch takes it.

## Not supported

- Inviting a team, or an account that can't read the repository. An
  [approved contributor](./contributions.md#approved-contributors) isn't invited to anything
- Write access by invite, or a list with more than one level
- Private tags and releases, and private branches in a wiki
- Sending private branches to webhooks or push mirrors
