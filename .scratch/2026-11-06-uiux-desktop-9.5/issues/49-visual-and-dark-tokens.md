# Visual consistency and dark-mode tokens

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent
Blocked by: —

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/visual-and-dark-tokens` | `.worktrees/fix+visual-and-dark-tokens` | `fix(ui): dark-mode control and code tokens, language colours, card icons` | polish (wave 3 re-score) | M | Dark +0.4, Visual +0.3 |

## Problem

Found by the wave 3 re-score.

1. Dark mode: some inputs and textareas are pure black inside grey cards while others take the card colour (Claude; `repo-settings`, `repo-new-file`, `repo-new`).
2. Dark mode: code blocks use a blue-tinted background unlike the neutral surfaces around them (Claude; `gist-detail`, `repo-blob`).
3. Dark mode: secondary controls (dashboard Filter, Last updated, the year select, inactive diff toggles) barely separate from the canvas (Codex; `home`, `pull-ready-files`).
4. Language dot colours differ between pages (TypeScript yellow on home, blue on repo pages) (Claude; `account-repos`, `home`).
5. Pinned repository cards on the org profile lead with a tiny, near-invisible glyph (Claude; `org-profile`).
6. Reaction "+" buttons sit flush against the comment card edge, and the issue header has a gap before the author (Claude; `issue-detail`).

## Scope

- One dark background token for form controls; map the syntax theme background to the neutral surface.
- Raise the dark secondary-control border or surface.
- One language-colour map used everywhere.
- The repository icon from Recently updated on pinned cards; card padding on reaction rows; drop the header gap.

## Files

- `tailwind/input.css`, `internal/highlight`, `cmd/server/frontend/static/code-themes.css` (`make generate-code-themes`)
- `components/input.templ`, `pinned_repo.templ`, `repo_list_row.templ`, `fragments/reactions.templ`, `pages/issue_detail.templ`
- matching mocks

## Acceptance criteria

- [ ] Dark form controls and code blocks use the neutral tokens
- [ ] Secondary controls in dark have visible bounds
- [ ] One language-colour map
- [ ] Mocks updated, light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-11 (wave 3 re-score): opened by ticket 22; ready-for-agent.
