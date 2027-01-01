# Maintainers push to a fork pull request's branch

Created: 2027-01-01
Category: enhancement
Status: done

Roadmap stream 19. Docs to read first: [git-transport](../../docs/git-transport.md),
[access-control](../../docs/access-control.md), [pr-merge](../../docs/pr-merge.md#pull-requests-from-a-fork),
[private-branches](../../docs/private-branches.md), [repo-rules](../../docs/repo-rules.md),
[contributions](../../docs/contributions.md), [ci](../../docs/ci.md#fork-pull-requests).

| Branch                     | Worktree                              | PR title                                                            |
| -------------------------- | ------------------------------------- | ------------------------------------------------------------------- |
| `feat/fork-maintainer-push` | `.worktrees/feat+fork-maintainer-push` | `feat(pulls): let maintainers push to a fork pull request's branch` |

**(Q1)** to **(Q7)** refer to the decisions at the end.

## Problem Statement

- A maintainer who wants to fix a typo or a conflict in a fork's pull request has to ask its author, or redo the work.
- **Update branch**, applying a suggestion and **Resolve conflicts** answer `422` for every pull request from a fork.

## Solution

A switch on the pull request, **Allow edits by maintainers**. While it is on, people who can write to the base repository
can push to that one branch of the fork, with Git or on the web.

"The grant" below is what the switch gives. "The base" is the repository the pull request merges into.

## User Stories

1. As an author, I want to let maintainers finish my pull request.
2. As the owner of a fork, I want that to open one branch and nothing else, and to be able to stop it.
3. As a maintainer, I want to push a fix to the pull request's branch over HTTPS or SSH.
4. As a maintainer, I want Update branch, suggestions, Resolve conflicts and the file editor to work there.
5. As the owner of a fork, I want its secrets to stay out of reach of people I didn't add to it.

## Implementation Decisions

### When the grant holds

One service method decides, for a user, a fork and a branch. It fails closed: a failed lookup refuses. All of this must
be true at that moment for at least one pull request:

- The pull request is open, from another repository, and its head is exactly this branch of this fork.
- The switch is on, and the person who turned it on can still manage the fork **(Q1)**.
- The user can write to the base by role. Admin mode, a deploy key and a Workflow token don't count.
- The user sees the pull request (`RefView.SeesPull`).
- Neither the user nor the pull request's author is banned from the base, and the user isn't banned from the fork.
- The base and the fork are live, and neither is archived or a pull mirror.
- The branch exists, isn't the fork's default branch **(Q5)** and isn't a private branch of the fork.
- No other open pull request from the branch has auto-merge on or is in a Stack. Without this, a push could reach the fork's `main`
  through an auto-merge that somebody set up inside the fork.

`CanWrite` doesn't change. It guards about 90 places, and the grant must reach only the ones listed under
[What it opens](#what-it-opens).

### The switch

- **Turning it on** needs `CanManage` on the fork, without admin mode **(Q1)**. A token needs `repo:write`, and its
  targets must cover the fork. `pulls:write` isn't enough, because the switch hands out write access.
- **Turning it off**: the pull request's author, and anyone who can manage the fork.
- **Default**: off **(Q2)**.
- **Where**: a checkbox on the New pull request form, and a row in the pull request's sidebar. Base writers see its
  state. Other readers see nothing.
- **Closing or merging turns it off for good**, in the statement that changes the state. A base writer can reopen a pull
  request, and must not bring back access to somebody's fork that way.
- **A transfer of the base or the fork** turns it off. The author agreed to other people.
- Timeline events `maintainer_edits_on` and `maintainer_edits_off`. Audit actions `pull.maintainer_edits.enable` and
  `.disable`, recorded on the fork.

### What it opens

| Path                                                     | With the grant                                                         |
| -------------------------------------------------------- | ---------------------------------------------------------------------- |
| `git push` over HTTP and SSH                             | An update of that branch. Any other ref in the push is refused         |
| Force push                                               | Yes **(Q6)**                                                           |
| Deleting, creating or renaming a branch, any tag         | No **(Q6)**                                                            |
| Edit, new, upload, rename and delete a file on the web   | Yes, committed to that branch. "Commit to a new branch" isn't offered  |
| Apply a suggestion or a batch                            | Yes **(Q7)**                                                           |
| Update branch, Resolve conflicts                         | Yes, under [Commits of the base](#commits-of-the-base) **(Q7)**        |
| Restack                                                  | Doesn't apply: a pull request from a fork is in no Stack               |
| Git LFS uploads                                          | No. A push may only point to LFS files that the fork has               |
| Packages, releases, settings, Runs, merging in the fork  | No                                                                     |

### In the receive-pack path

- HTTP `gitCanPush` and the SSH handler let a push in when `CanWrite` or a grant on any branch of the fork holds.
- `PushVet.Check` then asks for the exact ref, before any other rule, so both transports share it. It asks again at that
  point because a pack can take minutes to arrive, and the grant can end meanwhile. The refusal is
  `you may push only to the branch of a pull request that allows edits by maintainers`.
- A push that passed the check lands even if the pull request closes in the next instant, as if it had come just before.
- The same check guards web commits, through `RefCheck`.

### Whose rules apply

- **The fork's**: branch rules, push rules, push protection, the LFS pointer check and the archive check. The maintainer
  is judged as a writer who is on no list and has no bypass.
- **The fork owner's** storage quota, and the instance's pack and object limits.
- **The base's** push rules judge the commits at the merge, as they do today.

### Private forks (Q3)

- A maintainer who can't read the fork gets a `RefView` that sees only the granted branch, for fetch and push. Every
  other branch, tag and commit is missing. Its commits are in the pull request already.
- The pull request then names the fork to base writers. Turning the switch on says so first.
- The fork's pages, its API and LFS downloads stay `404`, so the file editor isn't offered there. The actions on the pull
  request's own pages work.

### CI (Q4)

- **The base**: nothing changes. A Run of a fork pull request waits for approval and has a token that only reads, also
  when a maintainer pushed.
- **The fork**: a push by grant starts no Run there, neither `push` nor `pull_request` of a pull request inside the fork, also one that is opened or reopened later. Those Runs get the fork's secrets.
- **Workflow files**: a push by grant that changes `.cloudzilla/workflows/`, `.cloudzilla/actions/` or an action file is
  refused, unless they end up as they are on the base branch. Otherwise the next push by the author would run the
  maintainer's Workflow with the fork's secrets. The exception lets Update branch bring in the base's own changes.
- **Accepted**: the author's next push runs the maintainer's other code in the fork, as it would after any pull.

### Commits of the base

Update branch and Resolve conflicts copy commits of the base branch into the fork, where other people may read them. Both
are refused when:

- the base branch is private, or
- the base is private, and the fork is public or the pull request's author can't read the base.

`copyObjects` copies them, as Sync fork does, and only once the merge is known to work.

### Several pull requests from one branch

A push moves the branch, so every open pull request from it follows, as today. Turning one switch off ends the access
only if no other pull request gives it.

### After the push

- `AfterPush` runs as for any push to the fork, apart from the Runs: webhooks, activity and open pull requests follow.
- The audit log of the fork records `pull.maintainer_push` with the pull request, the old commit and the new one. An
  author can find a commit there that a force push removed.

### API and storage

- `PATCH /api/v1/repos/{owner}/{repo}/pulls/{number}` and the create route take `allow_maintainer_edits`. `403` without
  the right on the fork, `422` for a pull request of the same repository or from the fork's default branch.
- A pull request's JSON has `allow_maintainer_edits` for its author, the fork's managers and base writers.
- Migration `224`: `pull_requests.maintainer_edits_by`, the person who turned it on. NULL is off, and deleting the
  account sets it to NULL.

## Testing Decisions

- **Transport**, over HTTP and SSH: the branch is accepted; another branch, a new branch, a tag, a delete and a mixed
  push are refused per ref.
- **Endings**: closed, merged, reopened, role lost, granter's role lost, ban, transfer, archive, fork deleted, and a grant
  that ends while a pack arrives.
- **Private fork**: the advertisement holds one ref, a commit of another branch can't be fetched or used as a base, and
  every page and API route of the fork stays `404`.
- **CI**: no Run with secrets in the fork, a waiting Run in the base, and the workflow file refusals.
- **Base commits**: each refusal above leaves no object of the base in the fork.
- Scopes and targets, the Workflow token, admin mode and deploy keys.

## Out of Scope

- A setting on a repository or an account that turns the switch on by itself.
- Git LFS uploads by grant, and browsing a private fork.
- Needing a new approval when a maintainer pushed: `ignore_stale_approvals` covers it as for any push.
- A `cz` command. `cz pr checkout` already sets the fork as the remote, so `git push` works after it.

## Shared files

`internal/router/router.go` (perhaps none), `docs/api-reference.md`, `mockups/COVERAGE.md`. Migration `224`. The create
path in `pull_handler.go` and `PullService.create`, which stream 15 also changes.

## Decisions

Agreed by the user on 2027-01-01, as recommended.

1. **Q1.** Only somebody who can manage the fork turns the switch on, and it ends when they no longer can. The author and
   the fork's managers turn it off.
2. **Q2.** Off by default.
3. **Q3.** On a private fork, the switch shows base writers the fork's name and that one branch, for fetch and push.
4. **Q4.** A maintainer's push starts no Run in the fork and can't change Workflow or action files, unless they end up as
   they are on the base branch.
5. **Q5.** A pull request from the fork's default branch doesn't get the switch.
6. **Q6.** Force pushes are allowed and logged. Deleting the branch isn't.
7. **Q7.** Update branch, suggestions, Resolve conflicts and the file editor work, within the limits on base commits.

Also agreed: closing, merging and transfers turn the switch off; the fork's rules and quota apply; bans end the access; a
push is refused while another open pull request from the branch has auto-merge on; no Git LFS uploads and no `cz` command.
