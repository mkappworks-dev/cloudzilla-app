# Who can contribute

**Settings → Contributions** sets who can open pull requests, open issues, start discussions and comment. It also keeps
one list of approved contributors, and bans people from the repository. `ContributionService` holds the rules. None of
it is about pushing, which always needs write access ([access-control](./access-control.md#repository-roles)).

## Levels

| Level      | Who passes                                           |
| ---------- | ---------------------------------------------------- |
| `everyone` | Every signed-in account that can read the repository |
| `approved` | People with write access and approved contributors   |
| `writers`  | People with write access                             |

| Action             | Covers                                                                   | Default    |
| ------------------ | ------------------------------------------------------------------------ | ---------- |
| Open pull requests | From a fork or from a branch                                             | `everyone` |
| Open issues        | A private issue needs write access at every level                        | `everyone` |
| Start discussions  | Replies count as comments                                                | `writers`  |
| Comment and react  | Issues, pull requests, line comments, discussion replies, every reaction | `everyone` |

**Delete what they opened** says whether authors may ask an administrator to delete their issues, pull requests and
discussions. It is on by default. See [deleting](./deleting.md#requests).

- A level only adds a condition to `CanRead`. Features that are off, mirrors, archived repositories and locks answer as
  they do without it.
- **Authors can always comment and react on what they opened**, unless it is locked or they are banned.
- **The Workflow token passes every level** for what its [`permissions`](./ci.md#the-workflow-token) let it write. A
  fork's Run has a token that only reads, so it opens nothing.
- [Admin mode](./access-control.md#admin-mode) passes every level and every ban, and is audited.
- Personal access tokens, OAuth apps and `cz` act as their user. Deploy keys can't open anything.

## Approved contributors

The list holds accounts and, in an organization's repository, that organization's teams. It gives no role: no push, no
private branch, no private issue, and a fork's Runs still wait for approval.

- An account must be able to read the repository when it is added. If it loses that access, its entry has no effect
  until the access is back.
- An addition works at once. The account is [notified](./notifications.md) (`contributor_approved`) when a level uses
  the list and it can't write already. A team notifies nobody.
- The list stays while no level uses it.
- Administrators alone see and change the list and the bans. A refused person learns the level, never a name.

## Bans

A ban stops one account from changing anything in one repository until somebody lifts it.

- **It caps the role at `reader`.** `RepoStore.EffectiveRole` and its SQL forms do that. So everything that asks
  `CanWrite` or `CanManage` refuses a banned collaborator or team member: pushes, branches, tags, merges, reviews,
  releases, the wiki and packages.
- **It refuses what needs only read access**: the four actions, on their own threads too. It also refuses editing and
  deleting their own comments, resolving conversations, uploading attachments, asking for a deletion and deciding on
  deployments.
- Reading, cloning, forking, starring and watching stay. To end reading in a private repository, remove the role as
  well.
- The owner, the owners of the organization and yourself can't be banned. Only the repository's owner can ban an `admin`
  or lift that ban.
- A ban takes the account off the approved list, and beats a team on it.
- **Their open pull requests from forks stay open and stop following the fork.** Nothing pushed to the fork reaches
  them, also when somebody else pushed it, and reopening one leaves its head where it was. A push by a banned person
  moves nobody's pull request. Neither does a push by a deploy key or a workflow while a banned person can push to the
  fork. Deleting the fork or its branch closes none of these. People with write access see a note on the author's pull
  requests. Lifting the ban, or a transfer that ends it, catches everything up.
- **A ban ends [edits by maintainers](./pr-merge.md#edits-by-maintainers).** A person banned from the base or the fork
  can't push to the fork's branch. Nobody can while the pull request's author is banned from the base.
- A ban on somebody who later becomes an owner has no effect.
- **Banning a collaborator asks whether to remove them too** (`remove_collaborator=1`), in the same transaction; the
  audit row then names the `removed_role`. By default the role stays, the list marks them Banned, and the role works
  again when the ban is lifted. In a private repository the role is also what lets them read.
- **Adding a banned account as a collaborator asks whether to lift the ban** (`lift_ban=1`, once the role is given).
  Without it, as from the API by default, the ban stays.
- The person gets no notification and no reason. The ban is in the audit log.

## Where the check is

`Check` and `CheckComment` return nil, `ErrBanned` or a `*ContributionRefused`. Services call them after `CanRead` and
before they look up a branch, so a refusal says nothing about a [private branch](./private-branches.md). A failed lookup
refuses and is logged. Pages ask `WouldRefuse` and `WouldRefuseComment`, which record no admin-mode use. The home page
asks `MayOpenPulls` for all its pushed branches at once, and its query must answer as `WouldRefuse` does.

| Path                                                                                           | Check                                   |
| ---------------------------------------------------------------------------------------------- | --------------------------------------- |
| `PullService.create`: the form, the API, `cz pr create`, `cz stack submit`                     | Open pull requests                      |
| Reverting and cherry-picking, before the branch is made                                        | Open pull requests                      |
| Reopening, retitling and editing a pull request, marking it ready                              | `CanWrite`, so a ban refuses it         |
| `IssueService.Create`: the form, the API, a project card made an issue                         | Open issues                             |
| `DiscussionService.Create`: the form, the API                                                  | Start discussions                       |
| `CommentService`, `PullLineCommentService`, `DiscussionService.CreateReply`, `ReactionService` | Comment and react                       |
| Editing or deleting a comment, resolving, attachments, deployment decisions                    | `CheckBan`                              |
| Imports, seeding, claiming an imported name                                                    | None: they record what already happened |

A new way to create one of these must call the same check.

## What refused people see

A sentence replaces the button, the form or the comment box, such as "Only people with write access and approved
contributors can open pull requests here." Signed-out visitors get it with a **Sign in** link where the level isn't
`everyone`. Someone banned reads "You can't contribute to this repository.", also from `git push`. The API answers `403`
with the sentence as `error`, and `cz` prints it.

## What happens to the settings

| Event                                                    | Levels   | Approved list           | Bans                                                                |
| -------------------------------------------------------- | -------- | ----------------------- | ------------------------------------------------------------------- |
| Transfer                                                 | Stay     | Accounts stay, teams go | Stay, except on the new owner or the owners of the new organization |
| Rename, archive, deletion and restore, visibility change | Stay     | Stays                   | Stay                                                                |
| Fork, copy of a template                                 | Defaults | Empty                   | None                                                                |
| Username rename                                          |          | Follows the account     | Follows the account                                                 |
| Account deleted                                          |          | Its entry goes          | Its ban goes                                                        |
| Team deleted                                             |          | Its entry goes          |                                                                     |
| [Settings file](./settings-file.md)                      | Carried  | Carried                 | Left out                                                            |

An approved list that loses its last name stays closed.

Every change is audited: `contributions.update` with the old and new levels or the names added and removed,
`contributions.ban` and `contributions.unban`. An import writes `repo.settings.import`.

## Managing it

These are page routes that need `CanManage` and a browser session; there is no JSON API.

| Route                                                                   | What it does                            |
| ----------------------------------------------------------------------- | --------------------------------------- |
| `POST /{owner}/{repo}/settings/contributions`                           | Saves the four levels                   |
| `POST /{owner}/{repo}/settings/contributions/approved` (`/{id}/delete`) | Adds or removes an approved contributor |
| `POST /{owner}/{repo}/settings/contributions/bans` (`/{id}/delete`)     | Bans an account or lifts its ban        |

Tables (migration 216): `repo_contribution_levels`, with no row meaning the defaults, `repo_approved_contributors` and
`repo_bans`.

## Not supported

- Bans across an account, an organization or the instance, and bans that end by themselves
- Banning from a comment's menu
- Asking to be approved
- Limits on how often somebody can open or comment
