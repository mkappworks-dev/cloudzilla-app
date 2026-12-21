# Copy: failed copy gives no help; the Copied pill covers the author

Created: 2026-12-22
Category: bug
Status: ready-for-agent

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex findings 24 and 63; Claude shard 3 (6) and shard 4 (28).
States `pull-conflicts-copied-viewport`, `repo-commits-copied-viewport`.

## Problem

When the clipboard refuses, `CommandCard` turns red and reads "Select to copy" for a moment but selects nothing.
`CopyButton` and `CopyText` ignore a refusal and always report "Copied". On the commit list at 390 the floating pill
covers "siteadmin committed": ticket 203 moved it off the hash and onto the line above.

## Scope

- A failed copy selects the text and says "Copy failed. Text selected, copy it by hand"
- `CopyButton` and `CopyText` report a refusal too
- On phones the confirmation takes a free spot beside the button or replaces its icon

## Acceptance criteria

- [ ] With the clipboard blocked, no copy control reports success
- [ ] At 390 the confirmation covers no text
- [ ] Mock and real match in both themes
