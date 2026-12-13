# Pull request compare gate, conflicting paths and closed states

Created: 2026-12-12
Category: enhancement
Status: done
Blocked by: —

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-5` | `.worktrees/fix+uiux-polish-wave-5` | — | polish (wave 4 findings) | M | Interaction +0.2, Edge +0.2, Features +0.2 |

## Problem

The pull request flow still leaves its edge states half-finished (wave 4, both reviewers):

1. The new pull request form says "main already has everything on this branch" yet keeps Title focused and Create pull
   request and Save as draft enabled (`pull-new`, `pull-new-compare`).
2. The conflict box explains the blocker and gives local commands but never names the conflicting files, even for an
   administrator (`pull-conflicts`, `admin-merge-box-conflicts`).
3. A draft says so four times (header badge, a "Blocked: Draft" line, an amber banner, the merge-box card), and a draft
   with conflicts loses the resolve instructions the non-draft box shows (`pull-draft`, `pull-draft-conflicts`).
4. Merged and closed pull requests end without a state card: no merge commit link, Delete branch or Reopen
   (`pull-merged`, `pull-closed`).

Shot names refer to the wave 4 capture (spec.md, Comments, 2026-12-12).

## Scope

- An empty comparison disables both submit buttons with the existing explanation, focuses the head branch selector,
  and re-enables them, keeping typed text, when the compare summary swaps to one with commits.
- The conflict box lists each conflicting path (from the merge check), linked to the file in the Files tab.
- A draft keeps the header badge and the merge-box card; the banner goes. A draft with conflicts shows the resolve steps.
- Merged and closed pull requests end with a state card: merge commit, Delete branch (when it still exists), Reopen
  (closed only).

## Files

- `internal/view/pages/pull_new.templ`, `pull_compare` fragment, `components/mergeability_box.templ`,
  `pages/pull_detail.templ`, `internal/service` merge check; mocks `pull_new.html`, `pr.html`

## Acceptance criteria

- [x] Each item in Scope done
- [x] `CreateFromHead` returns `ErrPullNoChanges` when head has no commits base lacks; the handler maps it to 422 with the compare page's sentence, with a handler test
- [x] One state card component for merged, merged-with-branch-gone and closed, with the merge commit link; buttons stay gated on `CanWrite`, readers see the text and link
- [x] The conflict box lists up to 10 conflicting paths linked to the Files tab, then "and N more"; a draft with conflicts shows the same resolve steps
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-12 (wave 4 re-score): opened by ticket 22.

2026-12-13 (triage): ready-for-agent. Decisions:

- The empty compare is enforced on the server as well: `PullService.CreateFromHead` has no check today, so a stale
  tab or `POST` with `head=base` opens a zero-commit pull request. New `ErrPullNoChanges`, mapped to 422 beside
  `ErrPullHeadNotInTree`. The UI gate (both submit buttons disabled, head selector focused, typed text kept) sits on top.
- Merged and closed already end with cards in `pull_detail.templ` (Delete or Restore branch for merged, Reopen for
  closed writers). What is missing is the merge commit link and any card for readers. One shared state card replaces
  the two inline blocks, with three variants: merged, merged with the branch gone, closed.
- Conflicting paths come from the merge check that already runs for the merge button, so no second merge. Cap 10, the
  rest as "and N more".
- A draft with conflicts shows the resolve steps a non-draft shows.

Order: first in the wave. 54, 55 and the other pull request template edits wait for it.

2026-12-13 (triage): all of 53–61 ship as one branch and one PR, `fix/uiux-polish-wave-5`, a commit per ticket in the order 53, 54, 55, 56, 57, 58, 59, 60, 61. `Blocked by` is that commit order. 60 stays its own commit so the vendored bundle can be reverted alone.

2026-12-13 (implementation): the merge methods return the commit they moved base to, and the handler records that as
the merge commit, so a push to base right after a merge can't be named instead. Pull requests merged before migration
164 show no merge commit link.
