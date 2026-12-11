# Visual consistency and dark-mode tokens

Created: 2026-12-11
Category: enhancement
Status: done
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

- [x] Dark form controls and code blocks use the neutral tokens
- [x] Secondary controls in dark have visible bounds
- [x] One language-colour map
- [x] Mocks updated, light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-11 (wave 3 re-score): opened by ticket 22; ready-for-agent.

2026-12-11 (Claude): shipped.

- Form controls: a new `--field` token (`bg-field`), white in light and `0 0% 100% / 0.04` in dark, replaces the mix of
  `bg-background`, `bg-transparent` and `bg-card` on every bordered input, textarea and select (127 in templates).
- Code: GitHub Dark, the default dark theme, now uses `hsl(var(--background))` in place of its blue-black `#0d1117`;
  the light default's `#f7f7f7` was already neutral, and themes a user picks keep their own background.
- Secondary controls: 94 bordered buttons, links and selects moved from `border-border` (10% white in dark) to
  `border-input` (35%, 3:1 on cards). In light both tokens are the same grey, so light mode does not change.
- One language-colour map, `components.LangColor` (GitHub Linguist's), now drives the home table, the repository lists,
  pinned cards and the languages bar; `languageDotClass` and `languageColorClass` are gone.
- Pinned cards lead with the repository icon; the reaction bar sits inside the comment's padding; an unlocked issue's
  empty badge slot no longer adds a gap before the author.
