# Visible labels, status names and chart alternatives

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent
Blocked by: —

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/a11y-labels-status-charts` | `.worktrees/fix+a11y-labels-status-charts` | `fix(a11y): visible labels, named status icons and chart text` | polish (wave 3 re-score) | M | Accessibility +0.6, Content +0.1 |

## Problem

Found by the wave 3 re-score.

1. The team member, repository and role selects and the gist filename input have only screen-reader labels; the visible context is a placeholder or the selected value (Codex, Claude; `org-team`, `gist-new`).
2. Run and commit status, charts and contributor sparklines rely on small icons and colour, with no axis labels, metric or period (Claude, Codex; `actions`, `repo-tree`, `repo-contributors`).
3. Dependency rows have no column headings (Codex; `repo-dependencies`).
4. Helper text in the tertiary grey looks borderline for contrast in light mode (Claude, unverified).
5. Icon-only edit, delete, add and close controls are small and have no tooltip (Claude, unverified).

## Scope

- Visible labels on those fields.
- Accessible names and tooltips on every status icon; charts get a caption with metric and period plus a text summary.
- Column headings on the dependency list.
- Measure the tertiary text token against WCAG AA and move readable text to the secondary token where it fails.
- 24px minimum targets and tooltips on icon-only controls.

## Files

- `internal/view/fragments/team_members.templ`, `team_repos.templ`, `gist_file_row.templ`
- `components/run_status_icon.templ`, `status_icon.templ`, `ci_badge.templ`, `sparkline.templ`, `mini_chart.templ`
- `pages/contributors.templ`, `dependencies.templ`; `tailwind/input.css` tokens
- matching mocks

## Acceptance criteria

- [ ] The listed fields have visible labels
- [ ] Status icons and charts have text equivalents
- [ ] Measured contrast passes AA for readable text
- [ ] Mocks updated, light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-11 (wave 3 re-score): opened by ticket 22; ready-for-agent.
