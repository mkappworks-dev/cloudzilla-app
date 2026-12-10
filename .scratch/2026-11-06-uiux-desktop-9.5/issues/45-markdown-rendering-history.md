# Rendered Markdown blobs, release notes and a compact commit list

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent
Blocked by: —

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `feat/markdown-rendering-history` | `.worktrees/feat+markdown-rendering-history` | `feat(repo): render Markdown files and release notes, compact commit history` | polish (wave 3 re-score) | M | Features +0.2, Visual +0.1, IA +0.1 |

## Problem

Found by the wave 3 re-score.

1. A `.md` file opens as highlighted source only, though the repo home renders the same README (Claude; `repo-blob`).
2. The releases list flattens release-note headings and bullets into plain lines (Claude; `repo-releases`).
3. Commit history uses one tall card per commit with no time (Claude; `repo-commits`).

## Scope

- Markdown blobs default to a rendered Preview with a Preview/Code switch.
- Render release notes as Markdown in the list (truncated) as on the detail page.
- Group commits by day in a compact list with the time.

## Files

- `internal/view/pages/blob.templ`, `releases.templ`, `commits.templ`
- `mockups/blob.html`, `releases.html`, `commits.html`

## Acceptance criteria

- [ ] Markdown files render by default with a code view one click away
- [ ] Release notes render as Markdown on the list
- [ ] Commits are grouped by day with times
- [ ] Mocks updated, light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-11 (wave 3 re-score): opened by ticket 22; ready-for-agent.
