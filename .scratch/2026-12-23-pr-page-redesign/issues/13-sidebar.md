# Sidebar: what needs a look, then details in cards

Created: 2026-12-23
Category: enhancement
Status: ready-for-agent
Blocked by: 12

Spec: [../spec.md](../spec.md).

## What to build

The Overview sidebar opens with what needs your attention, stays in view while you read, and puts everything else in
clear cards. Conversation shows the first card and the people.

## Scope

- First card: a row for comments (“5 unresolved, 2 on code”) that links to Conversation, a row about your own review,
  then Review changes or Finish review. It replaces the review row above the merge box. Tickets 15 and 16 add the “1
  changed file” and “4 new comments” wording. A reader never sees the review rows; an author sees only the pending
  one.
- The card sticks from `lg` up, and below `lg` stays outside the folded Details.
- The Stack card shows this pull request and its neighbours, highlights this one and folds the rest. Reviewers come
  next, then one card of groups: Assignees, Labels, Milestone, Linked issues, Participants. Then full-width
  Unsubscribe and Convert to draft buttons.
- Long lists fold behind “Show N more” or “+N”: four reviewers (changes requested first, then waiting, then approved),
  three assignees, five labels, three linked issues, six participants. A single extra one is never folded.
- Commits, Checks and Files changed have no sidebar.
- The edit menus in the sidebar keep working inside the cards and aren't cut off by the sticky one.

## Acceptance criteria

- [ ] Matches `pr.html` for reviewer, author and reader, with `#size=many` and a Stack of nine
- [ ] Sections with nothing in them follow the mock for a writer and a reader
- [ ] Tab order follows the page at every width
