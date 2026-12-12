# Pull request compare gate, conflicting paths and closed states

Created: 2026-12-12
Category: enhancement
Status: needs-triage
Blocked by: —

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/pull-request-state-boxes` | `.worktrees/fix+pull-request-state-boxes` | — | polish (wave 4 findings) | M | Interaction +0.2, Edge +0.2, Features +0.2 |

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

- [ ] Each item in Scope done
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-12 (wave 4 re-score): opened by ticket 22.
