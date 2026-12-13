# Merge box and header name every blocker

Created: 2026-12-13
Category: bug
Status: needs-triage

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-6` | `.worktrees/fix+uiux-polish-wave-6` | — | polish (wave 5 findings) | S | Interaction +0.2, IA +0.1 |

## Problem

The pull request page understates what stands between a branch and a merge (wave 5, both reviewers):

1. The merge box puts a green check on "3 commits ahead, 7 behind the base branch", so a stale branch reads as a pass
   (`pull-ready`, `pull-conflicts`, `pull-changes-requested`).
2. "Ready to merge" shows while the Files tab reports unresolved review threads, and the box never mentions them.
3. The header's BLOCKED line names one reason: a draft with conflicts and requested changes says only "Draft", while
   the merge box lists all three; the Files tab surfaces none of the others (`pull-draft-conflicts`,
   `pull-draft-conflicts-files`).
4. A closed pull request still shows "1 unresolved" (`pull-closed`, `pull-closed-files`).

Shot names refer to the wave 5 capture (spec.md, Comments, 2026-12-13).

## Scope

- Behind the base branch is a neutral or warning row, not a pass; Update branch stays beside it.
- Unresolved threads appear in the merge box as their own row (a blocker when branch protection requires resolution,
  otherwise a note).
- The header lists every blocker the merge box lists, on Conversation and Files alike.
- Closed and merged pull requests drop the unresolved count.

## Acceptance criteria

- [ ] Each item in Scope done
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-13 (wave 5 re-score): opened by ticket 22.
