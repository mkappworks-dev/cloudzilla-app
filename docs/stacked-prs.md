# Stacked pull requests

A Stack is a chain of open pull requests in one repository, each based on the head branch of the one below. The server
stores it and keeps the branches rebased on each other
([ADR 0012](./adr/0012-stacks-are-stored-and-restacked-by-the-server.md)). The terms (Bottom of the stack, Parent,
Child, Restack, Needs restack) are in the [glossary](../GLOSSARY.md).

## Model

`pull_stacks` holds the Stack; its members are the `pull_requests` rows with its `stack_id`, ordered by `stack_position`
(1 is the Bottom). `StackService` is the only writer of those columns, and keeps this true on every write:

- a member's base branch is the head branch of the member below, and the Bottom's base is no member's head;
- every member is open and its head branch is in the same repository, never in a fork;
- there are two or more members. A Stack left with one is dissolved.

`stack_base_sha` is the Parent commit a member was last built on, so its own commits start after it. `needs_restack` and
`restack_reason` say that the server couldn't restack it. The mark can outlast a dissolved Stack, and blocks the merge
there too.

## Joining

A new pull request whose base is the head branch of another open one joins that one's Stack (`StackService.Join`, called
from `PullService.Create`). It stays out, without an error, when:

- its author can't write to the repository, because opening a pull request needs only read access;
- the one below already has a Child: a Stack is a chain, not a tree;
- either head is in a fork;
- its own head is the default branch, which a restack would rewrite;
- its base is the default branch or a protected one. Otherwise a feature opened on `main` would stack on an open `main`
  → `production` pull request, and merging the feature would merge that too.

It also stays out when more than one open pull request has that head branch.

The New pull request page draws the Stack in its sidebar, with the new pull request on top, as soon as the pickers
describe one that would join. `PullService.StackBelow` asks what `Create` asks: write access, then
`StackService.joinChain`. That method decides for `Join` too, so put a new rule there. If the lookup fails, the page
logs it and leaves the card out. The Compare page never shows it, because it opens nothing.

`POST …/stacks` links existing pull requests, or adds to a Stack at the top
([api-reference](./api-reference.md#stacks)). Nothing in the web UI does, and a reopened pull request doesn't rejoin.
Joining keeps a Needs restack mark.

## Merging

`mergePull` hands a stacked pull request to `mergeStack`, which merges it and every member below it, or nothing. Each
member is checked as if it targeted the branch the Stack lands on, with its own reviews, checks and changes.
`PullRequest.OwnBase` says where those changes start. A refusal names the member. A draft, or a member that needs a
restack, blocks everything above it. `CodeService.MergeStack` builds each member on the result of the one below and
moves the base once. It refuses a member that holds commits the one below has dropped since: they are no member's own,
so no rule would check them. The base branch, commit range and merge commit are recorded per member, so its tabs show
only its own changes. `finishMerge` runs the side effects per member; push workflows and push mirrors run once. A custom
message goes to the pull request being merged, the others get their default. The response adds `merged_pulls`.

### After a merge

The next member's base moves to the branch the Stack landed on, and the chain above is restacked. Only then does
delete-on-merge remove the merged branches. Deleting a branch that a stacked pull request is based on answers `422`,
there and on the Branches page.

## Restack

`StackService` replays a member's own commits onto the new tip of the branch below it. It then does the same for each
member above, stopping at the first that can't be replayed. A member's own commits start at `stack_base_sha`, the commit
it was last built on. When the merge base with its Parent is nearer, they start there instead, so a force-pushed
Parent's old commits aren't replayed. Commits keep their author and message, and the instance commits them. It signs
only the copies of verified commits, so a restack can't carry an unverified one past a rule that requires signatures.
The branch moves by compare-and-swap, and the push side effects run as for Update branch.

Nothing moves, and the pull request is marked **Needs restack** with the reason, on any of these:

- a conflict;
- a merge commit in the range;
- a read-only repository;
- a head that is the default branch;
- a protection rule that blocks force pushes or the acting user's push.

Admin bypass doesn't apply to a restack. A writer resolves a conflict
[in the browser](#resolving-a-restack-conflict-in-the-browser) or the author fixes it locally. The push that puts the
branch back on its base clears the mark (`StackService.HeadPushed`).

A member is **out of date** when its branch lacks commits of the one below. That is computed when the page renders,
never stored. `POST …/pulls/{n}/restack` brings it and what is above it up to date. The Bottom is never restacked this
way: it has Update branch, which every other member refuses. The merge resolver is off above the Bottom too, because
both would merge into a branch that is meant to be replayed. The merge box points to `cz stack sync`. Both also refuse a
pull request marked Needs restack, in a Stack or not.

On a pull request that needs a restack, the merge box gives `cz stack sync` and the same rebase in plain git. It offers
Try again only when the restack could work now. `StackService.RetryRestack` replays the commits in memory on each view,
and a conflict or a merge commit hides the button.

### Resolving a restack conflict in the browser

**Resolve conflicts** on a pull request that needs a restack opens the merge resolver's page in a restack mode
(`restack_resolver.go`, `pull_resolve_restack_handler.go`). It goes through the pull request's own commits oldest first
and stops at each one with something to choose. It shows "This commit" against "Base", which holds the commits already
replayed. A review page ends it, and only **Restack branch** writes.

- **Answers live in the page.** Each request sends all of them, and `StackService.PreviewResolve` replays from the start
  in memory. A reload loses them; the browser warns first.
- **Three pins**: the base branch's tip, the commit the own commits start after, and the head. When one no longer
  matches, the answer is `409` and the page starts again.
- **Files that merge line by line are settled without asking.** Detection is per path, so once a file is resolved in one
  commit, every later commit that touches it conflicts too.
- **A commit its answers leave empty is dropped.** If all of them are, the restack is refused.
- **Rules**: `RewriteRefusal`, the default-branch rule and the read-only check run on every request, and a member below
  that also needs a restack goes first. Edited files pass push protection before the branch moves, because the scan
  after a web commit reads only the newest one.
- **Signing**: a copy is signed only when the original was verified, answered or not. The answers come from a signed-in
  writer, which is what the instance vouches for on a web edit. A commit answered by someone other than its author gets
  a `Co-authored-by` trailer.

`ResolveRestack` then ends as any restack does, the cascade above included. A merge commit, a branch rule, and the
conflicts [the merge resolver can't show](./pr-merge.md#resolving-conflicts-in-the-browser) still need a machine. One of
those in a later commit shows up only when that commit is reached.

## Merge box

Its Stack section is a numbered rail of the members that would merge, lowest first. This one is highlighted, and a
"stays open" line stands for those above. Each row has its own blockers (`mergeStackRow`), and a conflict with the
landing branch is shown on the lowest member that has it. A `409` or `422` from the Restack button re-renders the box
with status 200, because htmx doesn't swap a 4xx.

The merge button and the queue button name the head of every member that would merge. A push to any of them refuses the
merge, or adding to the [queue](./merge-queue.md) ([pr-merge](./pr-merge.md#merge-flow)).

## Approvals

A restack can leave the change to every file identical (`diffFingerprint`: path, mode and content before and after).
Then the reviews given on the old head move to the new one, so `ignore_stale_approvals` still counts them. Checks belong
to a commit and must pass again.

## Closing

Closing a member takes it out. The one above moves to its base and is restacked without its commits. Closing takes only
triage or a `pulls:write` token; without write access as well, nothing is rewritten and the one above is marked Needs
restack. A Stack left with one member is dissolved. Reopening doesn't rejoin.

[Deleting](./deleting.md#pull-requests) a member takes it out the same way.

## Auto-merge

Armed on a member, it merges everything up to it once all of them can merge. A check or review on any member tries every
armed one above it (`autoMergeAfter`, `mergesHead`). A draft below blocks it without disarming it. Linking an armed pull
request above another one disarms it, because it was armed for a merge into its own base. That records an
`auto_merge_disabled` event.

## Merge queue

When the branch that the Stack lands on has a [merge queue](./merge-queue.md), a member joins it with every member below
it, as one entry. They share the Runs and land together or not at all. A push to any of them takes the entry out. A
Stack with private members has [one more condition](./merge-queue.md#private-branches).

## Private Stacks

The branches of a private Stack share one invite list, so merging between them asks nothing. Merging down into a branch
more people can see needs one confirmation for all the members it lands ([pr-merge](./pr-merge.md#private-commits)).

## Permissions

| Action                               | Who                                    | Token scope          |
| ------------------------------------ | -------------------------------------- | -------------------- |
| See a Stack                          | anyone who can read the repository     | `repo:read`          |
| Join by opening a pull request, link | write access                           | `repo:write` to link |
| Restack, merge                       | write access; branch rules still apply | `repo:write`         |
| Close                                | triage, or the author                  | `pulls:write`        |

## Events

`stacked`, `unstacked`, `base_changed`, `restacked` and `needs_restack` are timeline events (`model.StackEventDetail`)
and [webhook actions](./webhooks.md#pull_request-stack-actions).

## Pages

Every tab has a "Stack 2 of 3" button in the header that opens the list of members (`pull_status.templ`). Overview also
has a Stack section at the top of the sidebar, and the lists a "2/3" chip (`stack.templ`, `merge_stack.templ`, all in
`internal/view/components/`). All of it is absent outside a Stack.

The header's list, the Stack section and the merge box link to the other members. Such a link keeps the current tab and
replaces `#main-content` and `#repo-sections` in place (`SwitchTo` in `stack.templ`, `static/pull-switch.js`). The page
goes to the top with focus on the title. A link with `data-pull-view` instead keeps the diff in view and focuses the
element it names. An error, a redirect or a page without the pull request tabs is loaded normally. So are the links to a
blocker, which carry a fragment. The links swap with `settle:0`, because settling puts the server's attributes back over
the ones the page's scripts have just set.

## `cz stack`

`cz stack create`, `submit`, `sync` and `view` manage the local branches: see [cli](./cli.md#stacks). `sync` is how an
author fixes a pull request that needs a restack.
