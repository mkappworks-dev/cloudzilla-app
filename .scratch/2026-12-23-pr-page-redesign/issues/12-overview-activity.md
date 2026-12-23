# Overview: description, merge box, activity

Created: 2026-12-23
Category: enhancement
Status: ready-for-agent
Blocked by: 07, 10

Spec: [../spec.md](../spec.md).

## What to build

Overview reads top to bottom: what the change is, whether it can land, what happened. Activity is a plain log below
the merge box, one line per event.

## Scope

- The description card has a plain header. The review row above the merge box stays until ticket 13 moves it to
  the sidebar.
- Activity merges `pull_events`, comments, reviews and resolved conversations, newest first, folded to six with “Show
  N older”. Comments, reviews and resolves are links to their card on Conversation, not copies of it.
- A resolved conversation is read from its `resolved_at`; it needs no new event type.
- Overview now needs event and comment data that `pagePull` loads for Conversation only. Load only what one line
  needs, and no rendered Markdown.

## Acceptance criteria

- [ ] Overview renders no comment bodies beyond a line of opening words
- [ ] Every event type in `pull_events` has a line, restack and dismissal included
- [ ] A pull request with 200 events loads Overview with a fixed number of queries
- [ ] `docs/pr-merge.md` (PR detail page) describes the order
