# Navigation consistency

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent

Source: [ticket 46](../2026-11-06-uiux-desktop-9.5/issues/46-navigation-consistency.md) of the desktop 9.5 effort,
agreed in a `/grill-with-docs` session on 2026-12-11. Beyond ticket 46's scope, this spec adds a full organization bar
(not only on team pages), a member-readable Teams tab, and an Explore bar.

## Problem

The wave 3 re-score found navigation that changes or vanishes from page to page:

1. The account tab bar disappears on Organizations and Transfers, Stars has no tab, and "Explore gists" is a tab while
   Explore repositories is not. No header link or tab reaches `/explore` (only the ⌘K palette does).
2. The organization profile has no tab bar (its views are links in the header), so team pages have nothing to share.
3. Pulse, Contributors and Dependencies keep Code selected and link to each other only from the repo home sidebar.
4. The tree view drops Go to file, Add file and Clone and lists the folder twice (side tree and table); repo home shows
   the description twice.
5. Pagination has five designs (`Pagination`, `PaginationLabeled`, `PaginationWithCount`, and hand-written pagers), and
   Next-only pagers give no position.
6. The home activity rail repeats identical "pushed to bright-harbor" rows with no commit detail.

## Decisions

### Header bars

`BasePage` carries at most one bar. The layout's slot (`layout.templ`, today `RepoSubnav` else `AccountSubnav`)
renders, in order of precedence: repository, organization, explore, account. A repository owned by an organization keeps
the repository bar.

### Account bar

The bar holds the signed-in user's own things, in this order (active keys in brackets):

`Overview [overview] · Repositories [repositories] · Stars [stars] · Gists [gists] · Pull requests [pulls] · Issues
[issues] · Attention [attention] · Activity [activity] · Organizations [organizations] · Settings [settings]`

- Stars opens `/stars`; Gists opens `/gists?tab=private`; Organizations opens `/organizations`. The `explore-gists` key
  goes.
- Child pages select their parent: `/repos/new`, `/repos/import`, `/repos/import/{id}`, `/repos/transfers` →
  Repositories; `/organizations/new` → Organizations; `/gists/new`, and the viewer's own gists (`/gists/{id}`, edit) →
  Gists.
- `/notifications` keeps no bar: it belongs to the header bell, not the account.

### Explore

- The header gets an "Explore" link to `/explore`, shown signed in and signed out.
- A new Explore bar, `Repositories · Gists`, on `/explore` and `/gists?tab=public`, and on another user's gist (Gists
  selected), for signed-in and anonymous viewers alike.
- `/gists?tab=private` shows the account bar with Gists selected and lists every gist the viewer owns, public and
  private, under "Your gists". The page's own Public/Private `TabBar`
  (`gists.templ`) goes, since the two bars now cover it; its counts go with it. No URL changes.

### Organization bar

The org profile, team pages and org settings share one bar, rendered with `components.SubnavTab`:

`Overview · Repositories · Packages · People · Teams · Settings`

- Overview `/{org}`, Repositories `?tab=repositories`, Packages `?tab=packages`, People `?tab=people`, Teams
  `?tab=teams`, Settings `/orgs/{org}/settings`.
- Overview, Repositories, Packages and People show to everyone who can see the organization, as today.
- Teams shows to members only: `TeamService.List` already requires membership. A non-member or anonymous `?tab=teams`
  falls back to Overview.
- Settings shows to whoever can manage the organization today (the `CanManage` that gates the settings page), placed
  `ml-auto` like the repository Settings tab.
- `?tab=teams` is a new view: the teams, each linking to its team page, with each team's member count.
  Creating, editing and deleting teams stays in org settings `#teams`; owners get a "Manage teams" link there.
- Team pages select Teams; the breadcrumb's "Teams" crumb links to `?tab=teams`. Org settings selects Settings.
- The profile header's links to Repositories, Packages and People (`org.templ`) go; the tabs replace them.

### Repository Insights

- The repository bar gets an Insights tab (key `insights`) between Packages and Security, linking to
  `/{owner}/{repo}/pulse`, ungated like Code. Pulse, Contributors and Dependencies already render their own empty
  states on an empty repository.
- Pulse, Contributors and Dependencies select Insights and share a side list (Pulse · Contributors · Dependencies) in a
  `224px` left column, as on `org_team.templ`.
- The ⌘K palette's repository pages (`palette.go` `repoPalettePages`) gain Insights.
- The repo home "Insights" sidebar block stays as a shortcut.

### One pager

One component, `components.Pager`, replaces every pager: `← Previous · Page N of M · Next →`, centred.

- When the total is unknown (the list only knows whether another page follows), the position reads `Page N`.
- A missing direction renders as `<span aria-disabled="true">`, so the position stays put.
- No pager when there is one page: a known total of 1, or page 1 with no next page.
- "Newer / Older" labels go; Previous is always the lower page number.
- Unknown-total lists stay without a count: commits, activity, gists, workflow runs, secret alerts. Known-total lists
  pass their total, including the account repositories list and the profile's repositories, stars and gists tabs.
- A page number past the end keeps each handler's current behaviour (clamping where it clamps today).
- Numbered page links (notifications, milestone detail) and the milestone "Showing 31–60 of 214" range go.

### Tree page

- Tree pages get the repo home toolbar row: ref picker, Go to file, Add file (write access only), Code (clone URLs and
  ZIP). One component, used by both pages.
- The side file tree starts collapsed on tree pages and open on file pages. An explicit toggle wins on both:
  `cz_tree_hidden` becomes three-state (absent → page default, `1` → hidden, `0` → shown), so `showTree` in
  `file_tree.js` writes `0` instead of deleting the cookie.

### Repo home

- The description shows once, under the title; About drops it and keeps website, license, topics and the rest.
- The Public / Private badge shows once: the header's, beside the repository switcher, which every repository page
  has. The repo home title drops its copy.

### Push grouping

- Consecutive push events (adjacent in the feed's newest-first order) by the same actor to the same repository and
  branch
  collapse into one row: "@mk pushed 3 commits to `main` in bright-harbor", then the newest commit's title.
- The count sums `PushSummary.CommitTotal`; branch and title come from the payload. A payload that does not parse is
  never grouped. No migration.
- One grouping function serves both the home rail and `/activity`, and both render through `components.ActivityRow`
  (home's own loop goes).
- Grouping runs on the page already fetched, so a page can hold fewer rows than its page size, and a group never spans
  pages. `hasMore` still counts events.

## Delivery

All seven tickets ship in one pull request from `fix/navigation-consistency`, titled
`fix(ui): one account tab bar, org tabs, Insights nav and one pager`, one commit per ticket, in the order 01, 03, 06,
02, 05, 04, 07 (each after its `Blocked by`). The order avoids conflicts: 04 rewrites pagers on pages 01 and 02 add bars
to, and 05 and 06 both edit `repo.templ`.

## Mockups

`mockups/shell.js` takes the new account tab list, an org tab list, the Explore bar, the Insights repository tab and the
Explore header link; `mockups/COVERAGE.md` and `index.html` list any new mock state. Each ticket names its mocks. Every
mock and real page it touches is checked at 1440×900 in light and dark, with screenshots of both in the PR.

## Out of scope

- Mobile layout of the bars beyond today's horizontal scroll.
- New counts for lists that page by "has more".
- Moving team management out of org settings.
