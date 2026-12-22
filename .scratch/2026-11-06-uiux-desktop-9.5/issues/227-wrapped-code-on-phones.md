# Wrapped diff lines lose their indent and split tokens at 390

Created: 2026-12-22
Category: bug
Status: done

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex finding 62; Claude shard 1 (12), shard 3 (12) and shard
8 (17). States `commit`, `pull-unresolved-link-viewport`, `w15-pull-thread-reply-open` at 390.

## Problem

A wrapped line restarts at the left edge under the sign (`fmt.Errorf("resolveSchema: empty` / `item")`), tokens split
mid-word (`&:e` / `mpty?`), and a sign can take a row of its own.

## Scope

- A hanging indent for wrapped lines, with the sign in its own column
- Wrap at token boundaries first; Wrap lines off scrolls sideways

## Acceptance criteria

- [x] At 390 no sign is on a row of its own and wrapped text never starts under the sign
- [x] Mock and real match in both themes

## Notes

- `cmd/server/frontend/static/diff-wrap.js` does what CSS can't: it keeps a sign and indentation on the row of the first
  token, and offers breaks after the punctuation inside long tokens. Copied text is unchanged.
- The commit page, the Files tab, suggestions, wiki history and the edit preview share the rule.
