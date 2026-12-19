# Conflict steps on phones, conflicting file unmarked, "not required to merge"

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex findings 9–12; Claude shard 3 (findings 11, 12, 14 and 21) and shard 5 (16). States `pull-draft-conflicts`, `pull-conflicts-copied-viewport`, `pull-draft-conflicts-files`, `w11-resolve-conflicts`, `pull-behind`, `pull-unresolved-threads`.

## Problem

At 390 `git switch chore/draft-conflict-dem…` and `git push origin chore/draft-conflic…` still clip with no cue, and the "Copied" chip covers the step title ("Merge main into fix/conflict-"). Files changed does not mark `.gitignore` as the conflicting file. The resolver puts Commit merge at the top, before the resolution work and away from its commit message. The merge checklist line "1 commit ahead, 5 behind the base branch · not required to merge" reads as if merging were optional.

## Scope

- Long commands wrap or scroll with a visible cue at 390; the copied confirmation does not cover text
- Conflicting files carry a conflict badge in the Files changed tree and header
- The resolver's commit button sits with the commit message, after the files
- The behind line says what is optional ("Updating the branch is optional")

## Acceptance criteria

- [ ] At 390 no command or title is hidden by clipping or the copied chip
- [ ] Files changed names the conflicting file
- [ ] Mock and real match in both themes
