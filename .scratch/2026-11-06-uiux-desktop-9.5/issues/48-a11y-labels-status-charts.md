# Visible labels, status names and chart alternatives

Created: 2026-12-11
Category: enhancement
Status: done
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

- [x] The listed fields have visible labels
- [x] Status icons and charts have text equivalents
- [x] Measured contrast passes AA for readable text
- [x] Mocks updated, light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-11 (wave 3 re-score): opened by ticket 22; ready-for-agent.

2026-12-11 (Claude): shipped, with both unverified findings checked first.

- Contrast (4) holds. Measured against WCAG 2.x: `text-muted-foreground` alone is 7.0:1 on the light background and
  6.7:1 on cards, but `/70` drops to 3.4:1 and 3.3:1, `/80` to 4.3:1 and 4.2:1, `/60` to 2.8:1, all under the 4.5:1 AA
  minimum for small text. Dark mode passes at `/70` (5.0:1 on cards) and fails at `/60` (4.0:1). Readable text at `/60`,
  `/70` and `/80` now uses the full token (48 template lines, the same in the mocks); `/70` stays on icons, `aria-hidden`
  separators and the 7rem error-page numerals, which need 3:1 and get 3.3:1 or more. Disabled pager labels keep `/40`.
- Icon-only controls (5) half hold. None is under 24px (the smallest are `h-6 w-6`), so target size needed no change; 20
  had no tooltip and now carry a `title` matching their label, the theme toggle's kept in step with its label. The diff
  line "+" button stays `/40` until hover: it is one of many per file and has its label.
- Visible labels on the team member, repository and role selects and the gist filename field; status icons carry an SVG
  `<title>` or `title` as their tooltip; Pulse charts and contributor sparklines get a caption and a text equivalent
  (`components.ChartSummary`); the dependency list shows its column headings.
