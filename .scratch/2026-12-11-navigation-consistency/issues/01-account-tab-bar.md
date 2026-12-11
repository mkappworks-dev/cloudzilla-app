# 01: One account bar, an Explore bar and an Explore link

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent

Spec: [spec.md](../spec.md) (Header bars, Account bar, Explore)

**What to build:** the account bar from the spec on every account page, an Explore bar on `/explore`, public gists and
others' gists, and an Explore header link.

**Blocked by:** None (can start immediately).

- [ ] `fragments/account_subnav.templ`: the ten tabs and keys from the spec; Gists → `/gists?tab=private`;
      `gistsTabHref` and the `explore-gists` key go
- [ ] `withAccountSubnav` added to `PageOrganizations`, `PageNewOrganization` (drop its "No AccountSubnav" note),
      `PageRepoTransfers` (`PageAccountStars` already passes `stars`, which today matches no tab); parent keys per
      the spec on `/repos/new`, `/repos/import`, `/repos/import/{id}`, `/gists/new`, own gist detail and edit
- [ ] `ExploreSubnavInfo` on `BasePage` and `fragments.ExploreSubnav` (Repositories · Gists); layout slot precedence
      repository > organization > explore > account
- [ ] `gist_page_handler.go`: `?tab=public` and others' gists → Explore bar; `?tab=private` → account bar, Gists;
      `gists.templ` drops its Public/Private `TabBar`
- [ ] Header "Explore" link to `/explore`, signed in and out (`layout/layout.templ`)
- [ ] `fragments/account_subnav_test.go` covers the tab list and keys; a router test that `/organizations`,
      `/organizations/new`, `/repos/transfers`, `/stars` and `/gists?tab=private` render the account bar with the
      right tab, and `/explore` and `/gists` the Explore bar
- [ ] Mocks: `shell.js` ACCOUNT_TABS, Explore bar and header link; stars, organizations, new_organization,
      repo_transfers, explore, gists, gist_detail. Checked at 1440×900 in light and dark, mock and real page,
      screenshots of both in the PR
