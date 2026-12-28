# Who can contribute: levels, approved contributors and bans

Created: 2026-12-28
Category: enhancement
Status: ready-for-agent

Roadmap stream [38](../../docs/roadmap/streams/38-pull-request-access.md). Written against `7d814e1c`, with private
branches merged. Docs to read first: [access-control](../../docs/access-control.md),
[private-branches](../../docs/private-branches.md), [settings-file](../../docs/settings-file.md),
[notifications](../../docs/notifications.md).

| Branch                     | Worktree                              | PR title                                                               |
| -------------------------- | ------------------------------------- | ---------------------------------------------------------------------- |
| `feat/pull-request-access` | `.worktrees/feat+pull-request-access` | `feat(access): choose who can contribute, and ban people from a repository` |

**(Q1)** to **(Q15)** refer to the decisions at the end.

## Problem Statement

- **Anyone can open pull requests.** `PullService.create` asks only `CanRead` on the base, so on a public repository
  every signed-in account can open one, from a fork or between two branches. In a private one, every reader can.
- **The same holds for issues, comments, discussion replies and reactions.** Starting a discussion is the opposite: it
  needs write access, and an owner can't open it up.
- **There is no way to stop one person.** Suspending an account covers the whole instance and needs a superadmin.

Pushing needs write access already. So do reopening, closing, editing and reviewing: `UpdatePull`, `BulkPulls` and
`SubmitReview` all ask `CanWrite`. Someone without it can't reopen even their own pull request.

## Solution

Repository settings get a section, **Contributions**, with three parts:

1. **Who can do what.** Four actions, each with a level.
2. **Approved contributors.** One list of accounts and teams that pass where a level includes them.
3. **Banned people.** Accounts that can't change anything in this repository.

## User Stories

1. As a maintainer, I want only people I know to open pull requests, so that strangers' junk doesn't reach me.
2. As a maintainer, I want to approve an outside contributor without giving them push access.
3. As an organization owner, I want to approve a whole team at once.
4. As a maintainer, I want to tighten issues or comments during a spam wave and relax them afterwards.
5. As a maintainer, I want everyone to be able to start a discussion.
6. As a maintainer, I want to ban one person and leave the repository open to everyone else.
7. As an outside contributor, I want to read who may open a pull request before I fill in the form.
8. As the author of an issue, I want to answer a question on it even when comments are restricted.
9. As an administrator, I want to copy the levels and the list to another repository.

## Implementation Decisions

### Levels (Q1, Q3, Q5)

| Level      | Who passes                                          |
| ---------- | --------------------------------------------------- |
| `everyone` | Every signed-in account that can read the repository |
| `approved` | People with write access, and approved contributors |
| `writers`  | People with write access                            |

| Action                      | Covers                                                                                    | Default    |
| --------------------------- | ----------------------------------------------------------------------------------------- | ---------- |
| Open pull requests          | From a fork or a branch                                                                   | `everyone` |
| Open issues                 | Private issues keep their own rule: write access                                          | `everyone` |
| Start discussions           | —                                                                                         | `writers`  |
| Comment and react           | Comments on issues and pull requests, line comments, discussion replies and all reactions | `everyone` |

- The defaults are what the code does today, for existing and new repositories. A repository with no row has them.
- **An author can always comment and react on their own issue, pull request or discussion (Q15)**, whatever the level.
  Locks and bans still apply. An account that claimed an imported record is its author.
- A level only ever adds a condition to `CanRead`. Turned-off features, mirrors and locks answer as before.

### Approved contributors (Q2, Q6, Q7, Q8, Q10)

- One list for the four actions, of accounts and, in an organization's repository, its teams.
- An account must be able to read the repository when it is added. If it loses that, its entry has no effect until
  access returns.
- It takes effect at once. An account that is newly added, can't write, and passes at least one level because of the
  list gets one notification, `contributor_approved`, with a link to the repository. A team notifies nobody.
- The list is kept while no level uses it, so that tightening everything for a day doesn't lose it.
- Only people with manage access see it and change it. The level of each action is visible to every reader.
- Being on the list shows no private branch. It gives no role, and nothing in CI: a fork's Runs still wait for
  approval.

### Bans (Q4, Q11, Q12, Q13, Q14)

- A ban names one account, in one repository, until somebody lifts it.
- **A ban caps the account's role at reader.** `EffectiveRole` and its SQL forms return at most `reader` for a banned
  account, so every existing `CanWrite` and `CanManage` check refuses it: pushes over HTTP and SSH, branches, tags,
  merges, reviews, releases, the wiki, packages and LFS uploads.
- What needs only read access asks about bans itself: the four actions, own threads included, editing and deleting own
  comments, resolving a conversation, uploading an attachment, and approving a deployment as a reviewer.
- Reading, cloning, forking, starring, watching and downloading stay. In a private repository, removing the role is
  what ends reading.
- **Who can be banned:** any account except the owner, an owner of the organization, and yourself. Only the repository's
  owner can ban or unban an `admin`, like every other change to that role.
- Banning someone takes them off the approved list, and a banned account can't be added to it. A ban also beats a team
  on the list.
- **Their open pull requests stay open and stop following their head.** `syncForkPulls` skips a pull request whose
  author is banned from the base, and a push by a banned person. The page says "New pushes don't reach this pull
  request, because its author is banned." to people who can write. Lifting the ban catches the heads up.
- The person gets no notification and no reason. A ban is in the audit log, not on any public page.

### Where the check lives

`ContributionService.Check(ctx, repo, userID, action)` and `CheckComment` return nil, `ErrBanned` or a
`*ContributionRefused` with the action and level. Services call them, not handlers. The ban-only checks sit in the
handlers, beside the check that the comment is the caller's own:

| Path                                                                    | Check                                                        |
| ----------------------------------------------------------------------- | ------------------------------------------------------------ |
| `PullService.create`: web form, `POST .../pulls`, `cz pr create`, `cz stack submit` | Pull requests, after `CanRead` and before any branch is looked up |
| `PullService.SetState` to `open`: page, API, bulk                       | Already `CanWrite`, in both handlers                         |
| `SetDraft`, retitling, editing                                          | Already `CanWrite`                                           |
| `IssueService.Create`: web form, `POST .../issues`, card conversion     | Issues                                                       |
| `DiscussionService.Create`: web form, API                               | Discussions, in place of the handlers' `CanWrite`            |
| `CommentService` and `PullLineCommentService`, create and reply         | Comments                                                     |
| `DiscussionService.CreateReply`                                         | Comments                                                     |
| `ReactionService`, all three toggles                                    | Comments, on the thread's author                             |
| Editing or deleting a comment, resolving, attachments, deployment review | Ban only                                                    |
| Import, seeding, claiming an imported name                              | No check: they record what already happened                  |

- **The check fails closed**: a failed lookup refuses and is logged.
- **Admin mode** passes every level and a ban, and is audited as an override, since `CanWrite` already does both. Pages
  use `WouldWrite`, so that showing a button records nothing.
- **Workflow tokens (Q9)** pass every level: `CanWrite` honours their grant, and only for a route their `permissions`
  admit for writing. A fork's token is capped at read and stays refused.
- **Personal access tokens and OAuth apps** act as their user. Scopes and targets are checked as before.
- **A deploy key** can't open anything, and a ban doesn't touch it.

### With private branches

- Refusals for creating depend only on the repository, the person and the level, and come before any branch name is
  resolved. A hidden branch and a missing one stay the same answer.
- Commenting looks the thread up with the viewer first, so a hidden pull request is still "not found" and never
  "you can't comment here".

### What people see (Q10, Q13)

| Who and where                                       | What                                                                                            |
| --------------------------------------------------- | ----------------------------------------------------------------------------------------------- |
| Pull requests, Issues, Discussions, Compare pages   | A line in place of the button: "Only people with write access and approved contributors can open pull requests here." |
| Signed out                                          | The same line with a **Sign in** link; with `everyone`, the button as today                     |
| The form's own address                              | The same sentence instead of the form, status `403`                                             |
| A form sent after the level changed                 | The form again with the sentence as its error, and the text kept                                |
| The comment box                                     | The sentence in its place, like the locked notice; no reaction picker                           |
| The **+** menu                                      | Leaves out what the viewer can't create                                                         |
| Someone banned                                      | "You can't contribute to this repository." in the same places                                   |
| JSON API                                            | `403` with the sentence as `error`                                                              |
| `cz`                                                | Prints the server's sentence and exits non-zero                                                 |
| `git push` by someone banned                        | Refused with the same words                                                                     |

`cz stack submit` pushes before it opens pull requests, and pushing already needs write access, so a level never stops
it halfway.

### Settings file (Q11)

A section `contributions` with `pull_requests`, `issues`, `discussions`, `comments` and `approved_contributors`. It
follows the file's rules: a missing field keeps its value, names that don't exist, are banned or can't read are left out
with a warning, and an import notifies newly added accounts. Bans don't travel, as collaborators don't; the export and
the docs say so.

### Lifecycle

- **Transfer:** levels, approved accounts and bans stay. Team entries go, with the teams' grants. A ban on the new owner
  is removed.
- **Rename, archive, soft delete and restore:** nothing changes.
- **Visibility change:** nothing changes. Accounts that can't read any more are asleep.
- **Fork, template copy:** start with the defaults and empty lists.
- **Account deletion:** its entries and bans go with it. **Username rename:** both follow the account.
- **Team deletion:** its entry goes. A list that lost its last name stays closed.

### Audit

`contributions.update` (old and new levels, names added and removed), `contributions.ban` and `contributions.unban`.

### Data

Migration 216:

- `repo_contribution_levels`: `repo_id` primary key and four `TEXT` columns, each checked against the three levels.
- `repo_approved_contributors`: `repo_id`, `user_id` or `team_id`, on the pattern of `repo_push_rule_allowances`.
- `repo_bans`: `repo_id`, `user_id`, `banned_by` (`ON DELETE SET NULL`), `created_at`.
- `contributor_approved` in `notifications_type_check`.

Routes are page routes under `/{owner}/{repo}/settings/contributions` that need a session. No JSON API manages the
settings, and no token scope admits them.

## Testing Decisions

- One table test walks every path above for each level and person: stranger, reader, approved account, approved through
  a team, writer, banned stranger, banned writer, admin mode, Workflow token.
- Every reopening path refuses an approved contributor, who can't write.
- `TestPrivateBranch_NoRouteLeaksIt` passes with every level strict, and an approved contributor who isn't invited gets
  the missing answer.
- A banned writer is refused over HTTP, SSH, LFS and the package registry, and their rows disappear from the SQL forms
  too: a private issue isn't listed for them.
- Real `cz` against a throwaway server for the refusals.

## Out of Scope

- Bans or defaults for an account, an organization or the instance
- Bans that end by themselves, with a reason, or made from a comment's menu
- A "Request access" button
- Letting people without write access push
- Limits per person or per hour

## Decisions

Answered by the user in the stream's thread on 2026-12-28.

1. Three levels: everyone, approved, writers.
2. A separate list, not the Reader role.
3. Nothing changes for any repository until someone changes it.
4. The scope is wider than pull requests: issues, discussions and comments too, with an allow list and a ban list. This
   replaced the first answer, pull requests only.
5. Each of the four actions has its own level.
6. One approved list for all of them, of accounts and teams.
7. Adding works at once and notifies the account.
8. The name is "Approved contributors". Someone taken off the list keeps updating the pull requests they have open.
9. Workflows always pass.
10. Refused people read a line in place of the button. Only administrators see the names.
11. The settings file carries the levels and the approved list. A ban applies to one repository.
12. A ban stops everything that changes something, pushes by writers included. Reading, forking and starring stay.
13. A banned person reads a plain line when they try, and is not notified.
14. A banned person's open pull requests stay open and stop updating.
15. Authors can always comment and react on what they opened.
