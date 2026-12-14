# Merge box: advisory rows say so, and the conflict row looks blocking

Created: 2026-12-14
Category: bug
Status: needs-triage

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-7` | `.worktrees/fix+uiux-polish-wave-7` | — | polish (wave 6 findings) | S | Interaction +0.1, Content +0.1 |

## Problem

The merge box mixes blockers and notes without telling them apart (wave 6, both reviewers):

1. "Ready to merge" / "Nothing blocks this pull request" sits above an amber "N behind the base branch" row and an
   "N unresolved threads" row, so a reader can't tell whether those block (`pull-ready`, `pull-owner-open`,
   `admin-merge-box-ready`).
2. The unresolved-threads row is plain text: no link to the threads, which live on the Files tab
   (`mergeability_box.templ:181`).
3. "This branch has conflicts with main" uses the same amber warning icon as the merely-behind row
   (`mergeRowIcon(false)`, `mergeability_box.templ:202`), while the banner and header chip for the same state are red
   (`pull-conflicts`, `pull-draft-conflicts`, `admin-merge-box-conflicts`).

Shot names refer to the wave 6 capture (spec.md, Comments, 2026-12-14).

## Scope

- Rows that don't block read as notes: a muted icon and wording that says so (for example "2 unresolved threads ·
  not required to merge"), and the ready headline stays true.
- The unresolved-threads row links to the Files tab at the first unresolved thread.
- A blocking row (conflicts, a failing rule) uses the destructive icon; amber stays for advisory rows.

## Acceptance criteria

- [ ] Each item in Scope done
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 6 re-score): opened by ticket 22.
