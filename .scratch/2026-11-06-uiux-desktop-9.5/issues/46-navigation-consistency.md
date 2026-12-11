# Account, organization and repository navigation consistency

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent
Spec: [2026-12-11-navigation-consistency](../../2026-12-11-navigation-consistency/spec.md)
Blocked by: —

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/navigation-consistency` | `.worktrees/fix+navigation-consistency` | `fix(ui): one account tab bar, org tabs, Insights nav and one pager` | polish (wave 3 re-score) | L | IA +0.5, Visual +0.1 |

## Problem

Found by the wave 3 re-score.

1. The account tab bar disappears on Organizations and Transfers, Stars has no tab, and "Explore gists" is a tab while Explore repositories is not (Claude; `organizations`, `account-stars`).
2. Organization team pages have no organization tabs (Claude; `org-team`).
3. Pulse, Contributors and Dependencies sit under Insights on the repo home but their pages keep Code selected with no Insights navigation (Codex; `repo-pulse`, `repo-contributors`).
4. The tree view drops Go to file, Add file and Clone and shows the file list twice; repo home shows the description and Public badge twice (Claude; `repo-tree`, `repo-home`).
5. Pagination has at least four designs, and Next-only pagers give no position (Claude; `activity`, `repo-commits`, `explore`).
6. The activity rail repeats identical "pushed to bright-harbor" rows with no commit detail (Claude; `home`).

## Scope

- Needs `/grill-with-docs`: which account pages share the bar, and where Explore lives, are IA decisions.
- One account tab bar on every account page; shared org tabs on team pages; an Insights local nav.
- Keep the tree toolbar on tree pages and show each repo fact once.
- One pager component (previous, position, next).
- Group consecutive pushes with branch, count and last commit title.

## Files

- `internal/view/fragments/account_subnav.templ`, `repo_subnav.templ`; `pages/org_team.templ`, `pulse.templ`, `contributors.templ`, `dependencies.templ`, `tree.templ`, `repo.templ`, `home.templ`
- `components/pagination.templ` and every page with its own pager
- matching mocks, `mockups/shell.js`

## Acceptance criteria

- [ ] Every account page shows the same tab bar
- [ ] Team pages carry the organization tabs; Insights pages share a nav
- [ ] One pager design across lists
- [ ] Mocks updated, light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-11 (wave 3 re-score): opened by ticket 22; ready-for-human: needs `/grill-with-docs` and `/to-spec` first.

2026-12-11 (grill): specced in [2026-12-11-navigation-consistency](../../2026-12-11-navigation-consistency/spec.md),
tickets 01–07; this ticket is done when they are.
