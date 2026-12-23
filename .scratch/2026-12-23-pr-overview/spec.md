# Pull request Overview and Conversation tabs

Created: 2026-12-23
Category: enhancement
Status: done

Docs to read first: [pr-merge](../../docs/pr-merge.md) (the merge box, blocker strip),
[stacked-prs](../../docs/stacked-prs.md) (the Merge box and Pages sections),
[htmx-patterns](../../docs/htmx-patterns.md).

| Branch             | Worktree                      | PR title                                                         |
| ------------------ | ----------------------------- | ---------------------------------------------------------------- |
| `feat/pr-overview` | `.worktrees/feat+pr-overview` | `feat(pulls): Overview and Conversation tabs, sectioned merge box` |

One PR, one commit per ticket.

## Problem Statement

- **The Conversation tab is a log, and the decision is at the bottom of it.** The page runs description, then the whole
  timeline (comments, reviews, restacks, label and assignee events), then the review prompt, the merge box and the
  comment editor. On a pull request with 30 entries the merge box is a screen or more below the fold, and the "Jump to
  merge box" link in the blocker strip exists only to work around that.
- **The name says discussion, the job is overview.** A reader opens the page to learn what the change is, whether it can
  land and what is left. History is the least-read part.
- **The stack block reads as a second box.** For a pull request in a Stack the merge box opens with a numbered list of
  the pull requests that merge together, then the usual rows, so the card has two lists with different jobs and no
  labels, and the first thing the reader sees is not the verdict.

## What other forges do

- **GitHub and Gitea / Forgejo**: one Conversation tab, the timeline first and the merge box under it, above the comment
  editor. It works because their timelines are short by convention; both link to the box from the header.
- **GitLab**: an Overview tab, the description, then the merge widget, then an Activity section whose filter switches
  between all activity, comments only and history only. Overview takes its order from this one.
- **Bitbucket and Gerrit**: the merge or submit control lives in the header, and the history is a section below.

## Solution

1. **The Conversation tab splits in two.** **Overview** keeps the URL, `/{owner}/{repo}/pulls/{n}`: description, one
   review row ("6 comments and reviews, 2 unresolved, last from ada", View conversation, Review changes), **merge box**. A merged
   or closed pull request shows its state card where the merge box was.
2. **Conversation** is a new tab at `/{owner}/{repo}/pulls/{n}/conversation`: unresolved conversations, then **Activity**,
   the timeline with the comment box above its entries, an All / Comments / History switch and a Newest first / Oldest
   first menu, neither of which makes a request. Comments is comments and review bodies; History is everything else. A
   review's threads fold behind "3 conversations, 2 unresolved". Its sidebar holds Reviewers, participants and
   Notifications.
3. **The merge box is one card with labelled sections.** Header (verdict and what is left), then **Stack** when there is
   one, then **Requirements for #N**, then the footer with the actions. The Stack section is a numbered rail of the pull
   requests that merge together, each with a state mark and its own blocker, the box's own row highlighted, and a muted
   "stays open" line for those above.
4. **Met requirements fold** into one "N requirements met" line, in a Stack or not. Blockers and notes stay in view.
5. **Unresolved conversations are cards** with the code they are about, every comment, Reply and Resolve.
6. **A long description folds** at a fixed height behind "Show full description".
7. **Conflict commands fold** behind "Resolve on your machine", under the list of files. They start open when the viewer
   has no Resolve conflicts button.

## Decisions (the tab split and the order menu are the user's, 2026-12-23; the rest are defaults, reopen any that is wrong)

- **A Conversation tab, not a section or a side panel.** With the comment box, open threads and history on it, Overview
  was still cluttered. The summary line keeps comments from going unnoticed. A side panel is cramped for code threads
  beside the metadata column and has to cover the page on a phone.
- **The comment box is on Conversation only**, directly above the entries, so a posted comment appears beside it.
- **Newest first by default**, with the order menu for reading a discussion from the start. The chosen order is
  remembered per browser; a new comment goes to the matching end.
- **Existing links to a comment** (`/pulls/{n}#comment-…`, in notifications, mail and webhooks) must reach Conversation. A
  fragment never gets to the server, so the links are changed where they are built, and Overview forwards an old one in
  the browser.
- **Without JavaScript** the description renders in full and the order is newest first.
- **The review prompt and the comment summary are one row** directly above the merge box.
- **The comment box is always the full editor.**
- **The "Jump to merge box" link goes.** On every other tab the blockers link to the merge box on Overview.
- **The Overview sidebar is unchanged**, including the Stack section at its top. Conversation shows the Stack strip under
  the title, like the other tabs.
- **No new data in the merge box.** `MergeabilityBoxData` and `MergeStack` keep their shape. Overview needs the comment
  count and the last comment's author and date.
- **Out of scope**: a full redesign away from the familiar forge layout, a discussion panel on Files changed, a sticky
  merge bar.

## Tickets

1. [Mock the Overview and the merge box](issues/01-mockups.md)
2. [Overview and Conversation tabs](issues/02-overview-layout.md)
3. [Merge box with Stack and Requirements sections](issues/03-merge-box-sections.md)
