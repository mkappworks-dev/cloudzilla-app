# Show only the diff since your review

Created: 2026-12-23
Category: enhancement
Status: needs-triage
Blocked by: 15

Spec: [../spec.md](../spec.md).

## What to build

A reviewer who comes back can see just what changed since their review, not the whole diff of every file that changed.

## Scope

- No mock exists yet. Mock it first in `mockups/pr_files.html`.
- The plain case compares the reviewed commit with the head.

## Open questions

- After a restack or an update from the base, comparing the two heads also shows the base's changes. Hide them, mark
  them, or fall back to whole files?
- Can someone comment on that view? A thread is anchored to a line of the pull request's own diff.
- Where does the switch live: beside “N changed since your review”, or in the diff options?

## Acceptance criteria

- [ ] To be written once the questions below are answered
