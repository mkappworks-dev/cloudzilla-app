# Review threads on phones: excerpts, headers and the linked file

Created: 2026-12-22
Category: bug
Status: ready-for-agent

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex findings 74, 75 and 77; Claude shard 2 (12), shard 3 (7
and 10), shard 7 (34 and 35) and shard 8 (17). States `pull`, `pull-unresolved-threads*`,
`pull-unresolved-link-viewport`, `w12-pull-unresolved-entry-viewport`, `w15-pull-thread-reply-open` at 390.

## Problem

Resolve sits beside paths and comments cut to one line, some with the same opening. A linked thread scrolls its file
name out of view. Comment headers wrap into two ragged columns, and with a reply open the suggestion sits in three
nested boxes.

## Scope

- Thread excerpts take two lines or expand in place; paths are cut at a segment
- A linked thread names its file and line
- The date drops under the author at 390
- Nested boxes in a thread lose their inner border and padding below `sm`

## Acceptance criteria

- [ ] At 390 a thread can be read in full before it is resolved
- [ ] Mock and real match in both themes
