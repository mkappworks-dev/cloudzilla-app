# Gist reuse actions and comments

Created: 2026-12-11
Category: enhancement
Status: done
Blocked by: —

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `feat/gist-reuse-and-comments` | `.worktrees/feat+gist-reuse-and-comments` | `feat(gists): reuse actions and comments on a gist` | polish (wave 3 re-score) | M | Features +0.3, Interaction +0.1 |

## Problem

Found by the wave 3 re-score.

1. The gist page shows files with no Star, Fork, Raw, Copy or Download control, though the gist list shows star and fork counts (Claude high, Codex; `gist-detail`).
2. There is no comment thread on a gist (Claude).

## Scope

- A header action row: Star, Fork, and Edit and Delete for the owner; Download all as an archive.
- Per file: Raw and Copy (with a "Copied" confirmation).
- A comment thread under the files, reusing the issue comment components.

## Files

- `internal/view/pages/gist_detail.templ`; gist handlers, service and store
- `internal/db/migrations/` for gist comments
- `mockups/gist_detail.html`

## Acceptance criteria

- [x] A gist can be starred, forked, downloaded, and each file copied or opened raw
- [x] A gist has a comment thread
- [x] Mocks updated, light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-11 (wave 3 re-score): opened by ticket 22; ready-for-agent.

2026-12-11 (Claude): shipped. Star, Fork, Download all and per-file Copy and Raw; a Markdown comment thread (migration
147). Gist comments send no notifications and cannot be edited or deleted, matching issue comments.
