# Pull request page redesign

Created: 2026-12-23
Category: enhancement
Status: done

Builds on [pull request Overview and Conversation tabs](../2026-12-23-pr-overview/spec.md), already on this branch, and
replaces parts of it: the review row on Overview, the All / Comments / History filter, and the comment box above
Activity.

Docs to read first: [pr-merge](../../docs/pr-merge.md), [stacked-prs](../../docs/stacked-prs.md),
[htmx-patterns](../../docs/htmx-patterns.md), [mockups COVERAGE](../../mockups/COVERAGE.md).

Seven stacked PRs, one commit per ticket. Each branch starts from the one it is based on, not from `main`, and leaves the
app complete if the work stops there. B and C are built side by side on A; C is moved onto B before D starts, so D has
both.

| PR | Branch                        | Tickets                | Base  | PR title                                                           |
| -- | ----------------------------- | ---------------------- | ----- | ------------------------------------------------------------------ |
| A  | `feat/pr-conversations`       | the spec it builds on  | main  | `feat(pulls): Overview and Conversation tabs, multi-line comments` |
| B  | `feat/app-look`               | 02, 03, 04, 05, 06, 21 | A     | `feat(ui): one meaning per colour and button style`                |
| C  | `feat/pr-comment-replies`     | 08, 09, 10             | A     | `feat(pulls): reply to and resolve every comment`                  |
| D  | `feat/pr-pages`               | 01, 07, 11, 12, 13     | C     | `feat(pulls): redesigned Overview and Conversation`                |
| E  | `feat/pr-comment-boxes`       | 17, 18, 20             | D     | `feat(pulls): comment from any tab and switch inside a Stack`      |
| F  | `feat/pr-files-panel`         | 14, 15, 16, 19         | D     | `feat(pulls): file panel, folded conversations and what is new`    |
| G  | `feat/pr-files-view`          | 22, 23                 | F     | `feat(pulls): choose which changes show, review from any tab`      |

Tickets 11 and 12 stay in one PR: 11 takes the history off Conversation and 12 puts it on Overview.

## Problem Statement

- **You can't tell what needs you.** A returning reviewer has to reread the conversation and the diff to find what is
  new.
- **Most comments are dead ends.** A general comment or a review summary can't be replied to or resolved, so answers
  land at the end of a timeline, away from the question. A second review by the same person overwrites the first one's
  summary.
- **Comments get in the way of the code.** Every thread sits between the lines and pushes the diff apart.
- **The chrome competes with the content.** Stack and blockers take two rows whose height changes between tabs, the tabs
  scroll away, and on a phone some are off screen.
- **Looks don't carry meaning.** Badge colours and button styles vary by page, light grey boxes blur into the page, and
  some field borders and grey text are too faint.

## Solution

The mocks are the design. Where this text and a mock disagree, the mock wins.

1. **Overview** says what the change is, whether it can land and what happened: description, merge box, then a
   one-line-each activity log. Its sidebar opens with what needs a look.
2. **Conversation** has two groups, Unresolved and Resolved. Every comment can be replied to and resolved.
3. **Files changed** has a panel for files and comments, conversations that fold out of the code, and a filter for what
   changed since your review.
4. **On every tab**: one status line, tabs that stay on screen, and an Add comment button.
5. **Across the app**: white cards on a tinted page, one meaning per badge colour, one job per button style.

| Mock                                                           | Shows                                     |
| -------------------------------------------------------------- | ----------------------------------------- |
| `mockups/pr.html`                                              | Overview and Conversation, in every state |
| `mockups/pr_files.html`, `pr_commits.html`, `pr_checks.html`   | The other tabs                            |
| `mockups/buttons.html`, `mockups/badges.html`                  | The button and badge rules                |

Run them with `make mockups`. The Mock state button on `pr.html` and `pr_files.html` reaches every state; COVERAGE.md
describes each one.

## User Stories

1. As a reviewer, I want to see how many comments are new to me, so that I read only those.
2. As a reviewer, I want to know which files changed since my review, so that I don't reread the rest.
3. As a reviewer, I want the review box beside the diff, so that I can look at the code while I write my verdict.
4. As a reviewer, I want to step through unresolved conversations, so that I miss none.
5. As a reviewer, I want to fold comments away, so that I can read the code as code.
6. As a reviewer, I want my earlier summary kept when I review again, so that the replies to it still make sense.
7. As an author, I want to reply to any comment where it stands, so that the answer sits with the question.
8. As an author, I want to resolve a general comment, so that the list shows only what is left.
9. As an author, I want the first blocker named in the header, so that I know what to fix from any tab.
10. As an author of a Stack, I want to move between its pull requests without a page load, so that I keep my place.
11. As a commenter, I want to comment from any tab, so that I don't lose what I was looking at.
12. As a commenter, I want an unsent comment kept, so that a stray click costs nothing.
13. As a writer, I want the merge box near the top, so that I can merge without scrolling past the history.
14. As a reader, I want what happened as a short log, so that I can catch up quickly.
15. As a phone user, I want all tabs and repository sections in reach, so that I don't scroll sideways to find them.
16. As a person with low vision, I want visible field borders and readable grey text, so that I can use every page.
17. As a keyboard or screen reader user, I want every box, marker and menu to be named and reachable, so that nothing
    depends on a mouse or on colour.
18. As someone without JavaScript, I want to read every comment and post one, so that the page still works.
19. As a reviewer, I want to find a file by name, so that a change of hundreds of files is usable.
20. As a reviewer, I want to list every comment by file, so that I can go straight to one.
21. As a reviewer, I want to open a folded conversation beside its line, so that the code doesn't move.
22. As a reviewer, I want to resolve with my reply, so that closing a point takes one step.
23. As a reviewer, I want pending comments counted on the review button, so that I don't forget to publish them.
24. As a commenter, I want to edit or delete my comment, so that I can fix a mistake.
25. As a commenter, I want replies kept when I delete the comment above them, so that others' words aren't lost.
26. As someone following a link from a mail, I want the right conversation to open, so that I don't search for it.
27. As a writer, I want a general comment never to block a merge, so that a closing remark doesn't hold up a release.
28. As a writer, I want long lists of people and labels folded, so that the sidebar stays short.
29. As a reader without write access, I want no controls I can't use, so that the page is quiet.
30. As a new visitor to an old pull request, I want nothing marked new, so that the marks mean something.
31. As anyone, I want a colour or a button style to mean the same on every page, so that I learn it once.
32. As anyone, I want the red button only where something is about to be deleted, so that I notice it.
33. As an API or `cz` user, I want the present endpoints and fields to stay, so that my scripts keep working.

## Implementation Decisions

- **Three kinds of conversation, two tables.** Conversations on code stay `pull_review_threads`. General comments and
  review summaries are top-level rows in `comments`, with replies one level deep. A summary becomes a comment because
  `pull_reviews` holds one row per reviewer and overwrites it.
- **Only conversations on code can block a merge.** That is what `require_resolved_threads` means today.
- **The Conversation count is conversations**, resolved ones included, not comments plus reviews.
- **What is new is stored per person**, and starts from a person's first visit, so an upgrade doesn't mark everything
  new.
- **Changed since your review compares file contents** between the reviewed commit and the head. It is separate from
  Viewed, which is a mark per file.
- **Overview shows links to conversations, never copies**, so each comment has one home and one anchor.
- **One script places both boxes** (Add comment, Review changes): under the button from `lg` up, a bottom sheet below.
- **Reactions and the merge box's rules are unchanged.** No ADR is contradicted; Stacks stay as ADR 0012 has them.
- **JSON API**: comments gain fields and nothing is removed, so `cz` keeps working.
- **Buttons and badges change in batches.** The shared components go first, then hand-written copies folder by folder,
  so the app builds and passes its tests after every ticket.
- **Pull request scripts bind once** before anything swaps page content in place.

## Rules for every ticket

- The mock is updated in the same commit if the page has to differ from it, and COVERAGE.md loses each “The app …”
  sentence that stops being true.
- Checked against the mock at 1440, 820 and 390 in light and dark, and with JavaScript off.
- `make generate-templ`, `make lint` and the package's tests pass; `npm run fmt:check` passes after a doc edit.
- No new query per row or per tab: the header's counts are loaded once for all five tabs.

## Testing Decisions

Test what a person or an API client sees. Three existing levels are enough, and no new one is needed:

1. **Page requests through the router with a database**, the main level: status codes, who may see what, counts and
   anchors. The present Conversation page and line comment tests work this way.
2. **Service tests with a database** where there are rules: conversations, what is new, files changed since a review.
   The line comment and pending review tests are the examples.
3. **Component tests on rendered HTML** for states with no data behind them: badges, blockers, folded lists.

Placing, stepping, folding and focus are checked in a real browser. Attach the screenshots to the PR.

## Out of Scope

- New review rules, reactions on code comments, or real-time updates.
- The same conversation design on issues and discussions.
- Resolving a restack conflict in the browser, which has
  [its own spec](../2026-12-23-restack-conflict-resolver/spec.md).

## Tickets

1. [Pull request scripts can run twice](issues/01-scripts-bind-once.md)
2. [White cards, stronger edges and readable grey text](issues/02-container-colours.md)
3. [One job per button style: the shared component](issues/03-button-component.md), after 02
4. [One meaning per badge colour: the shared component](issues/04-badge-component.md), after 02
5. [Hand-written buttons and badges: shared components and fragments](issues/05-handwritten-shared.md), after 03, 04
6. [Hand-written buttons and badges: pages](issues/06-handwritten-pages.md), after 03, 04
7. [Pull request header, status line and sticky tabs](issues/07-header-and-tabs.md), after 02
8. [Reply to a pull request comment](issues/08-reply-to-comments.md)
9. [Keep every review summary, and reply to it](issues/09-keep-review-summaries.md), after 08
10. [Resolve any conversation](issues/10-resolve-conversations.md), after 09
11. [Conversation tab with Unresolved and Resolved groups](issues/11-conversation-tab.md), after 04, 10
12. [Overview: description, merge box, activity](issues/12-overview-activity.md), after 07, 10
13. [Sidebar: what needs a look, then details in cards](issues/13-sidebar.md), after 12
14. [File list and comments panel on Files changed](issues/14-file-panel.md), after 04, 07
15. [Files changed since your review](issues/15-changed-since-review.md), after 13, 14
16. [Remember which comments you have read](issues/16-new-comments.md), after 11, 13
17. [Add a comment from any tab](issues/17-add-comment.md), after 01, 07, 11
18. [Review changes opens under its button](issues/18-review-popdown.md), after 17
19. [Fold conversations on the diff and step through them](issues/19-fold-conversations.md), after 01, 14
20. [Switch between a Stack’s pull requests in place](issues/20-switch-in-stack.md), after 01, 13, 17
21. [Repository menu as a bottom sheet on phones](issues/21-repo-menu-sheet.md)
22. [Show only the diff since your review](issues/22-diff-since-review.md), after 15
23. [One toolbar, commit ranges and review from every tab](issues/23-files-toolbar-and-commit-ranges.md), after 22
