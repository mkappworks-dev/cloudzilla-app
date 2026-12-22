# Phone issue rows and metadata: cut summary, lock on its own line

Created: 2026-12-22
Category: bug
Status: done

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex findings 66 and 67; Claude shard 1 (7 and 10), shard 4
(17) and shard 6 (35). States `issue`, `issue-closed`, `new-issue`, `w13-*-metadata-open`, `issues`,
`issues-list-dark-dividers` at 390.

## Problem

The metadata toggle lists absent values until it is cut ("No assignees · No labels · No priorit…"). In lists, the lock
of a private issue takes a line of its own above a title that wraps.

## Scope

- The summary names what is set and counts the rest
- The lock stays on the first line of the title

## Acceptance criteria

- [x] At 390 the summary is never cut mid-word
- [x] The lock and the first word of the title share a line
- [x] Mock and real match in both themes

## Comments

With one field unset the summary names it ("No milestone"), with more it says "2 not set", and with none set "None set" beside
a Details label. A long summary wraps to a second line instead of being cut. The pull request, discussion and new pull
request pages share the component, so they changed too.
