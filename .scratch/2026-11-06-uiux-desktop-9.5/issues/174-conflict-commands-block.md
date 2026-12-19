# Conflict commands: one Copy over a sequence with a manual step

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 13 re-score (audit.md, "Wave 13 re-score"): Codex finding 1 and Claude shard 3 finding 3 (`pull-conflicts`, `pull-draft-conflicts`, `pull-conflicts-copied-viewport`).

## Problem

The resolve-locally commands are one code block with one Copy, but the sequence needs a manual edit halfway and ends in a literal `git add <files>`. At 390 long lines clip with no scroll cue and the Copy button sits over line 2.

## Scope

- Split the block into numbered steps: fetch and merge (copyable), "fix the conflicted files" as prose, then add, commit and push (copyable) with the conflicted paths filled in instead of `<files>`
- Each command block scrolls horizontally inside its card, and Copy sits in a header row, not over the code

## Acceptance criteria

- [ ] No copyable step contains a placeholder or needs an edit
- [ ] At 390 no command is clipped without a scroll cue and Copy covers no text
- [ ] Mock and real match in both themes
