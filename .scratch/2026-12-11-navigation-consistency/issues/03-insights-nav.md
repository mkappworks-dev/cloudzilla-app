# 03: Repository Insights tab

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent

Spec: [spec.md](../spec.md) (Repository Insights)

**What to build:** an Insights repository tab and a shared side list on Pulse, Contributors and Dependencies.

**Blocked by:** None (can start immediately).

- [x] `repo_subnav.templ`: Insights (key `insights`, ungated, with an icon) between Packages and Security →
      `/{owner}/{repo}/pulse`
- [x] `insights_page_handler.go` (both pages) and `dependency_page_handler.go` pass `"insights"`
- [x] Side list Pulse · Contributors · Dependencies in a `224px` left column with `aria-current` on the current page
- [x] `palette.go` `repoPalettePages` gains Insights; `fragments/palette_pages_test.go` stays in step
- [x] `repo_subnav_test.go` covers the tab; a test that each Insights page marks it active
- [ ] Mocks: `shell.js` REPO_TABS; pulse, contributors, dependencies. Checked at 1440×900 in light and dark, mock and
      real page, screenshots of both in the PR
