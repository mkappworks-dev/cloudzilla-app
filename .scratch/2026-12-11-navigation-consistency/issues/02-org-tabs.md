# 02: Organization bar and a Teams tab

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent

Spec: [spec.md](../spec.md) (Organization bar)

**What to build:** one org bar on the org profile, team pages and org settings, and a member-only `?tab=teams` view.

**Blocked by:** 01 (layout slot and `BasePage` bar fields).

- [x] `OrgSubnavInfo` on `BasePage` and `fragments.OrgSubnav` via `components.SubnavTab`
- [x] Tabs per the spec; Teams only for members, Settings only with `CanManage` (`ml-auto`)
- [x] `user_page_handler.go` org branch: a `showTeams` case next to `showAllPeople` and `showPackages`, loading
      `TeamService.List`; non-members and anonymous viewers fall back to Overview
- [x] Teams view: each team with member and repository counts and a link to its page; "Manage teams" →
      `/orgs/{org}/settings#teams` for managers
- [x] `PageOrgTeam` selects Teams and its "Teams" crumb → `?tab=teams`; `PageOrgSettings` selects Settings
- [x] `org.templ` header links to Repositories, Packages and People go
- [x] Tests: Teams and Settings gating for anonymous, non-member, member and owner; `?tab=teams` falls back for a
      non-member
- [ ] Mocks: `shell.js` org tab list; org_profile (plus a teams-tab state), org_team, org_settings; COVERAGE.md and
      index.html list the teams state. Checked at 1440×900 in light and dark, mock and real page, screenshots of both in
      the PR
