# Compare preview on a new pull request

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent
Blocked by: —

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `feat/pull-new-compare-preview` | `.worktrees/feat+pull-new-compare-preview` | `feat(pulls): show the comparison before opening a pull request` | polish (wave 3 re-score) | M | Features +0.2, Content +0.1 |

## Problem

Found by the wave 3 re-score.

1. "Open a pull request" promises a comparison but shows no commits, diffstat, diff or mergeability before the PR is created (Claude; `pull-new`).
2. The default squash title is "Squash merge branch 'fix/load-event' into 'main'", ignoring the PR title and number (Claude; `admin-merge-box-form`).

## Scope

- Under the branch pickers: commit list, diffstat, the diff (reusing the Files changed renderer, collapsed past a size limit) and the conflict state; refresh when a branch changes.
- Default the squash commit title to `<PR title> (#n)` with the commit list as the body.

## Files

- `internal/view/pages/pull_new.templ`, `components/mergeability_box.templ`
- pull handlers and `CodeService` compare helpers
- `mockups/pull_new.html`, `pull_detail.html`

## Acceptance criteria

- [ ] A new PR shows commits, diffstat, diff and mergeability before it is created
- [ ] The squash title defaults to the PR title and number
- [ ] Mocks updated, light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-11 (wave 3 re-score): opened by ticket 22; ready-for-agent.
