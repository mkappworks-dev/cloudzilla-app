# Mock ↔ templ audit

Created: 2026-11-06 (main @ 1c7e2d2). Desktop scope.

86 mocks in `mockups/` compared against `internal/view/**.templ`. Static code read by 4 auditors + screenshots.

## Verdicts

- 1:1: commits, new_file, dependencies, code_search, topic, discussion_detail, discussion_detail_locked, discussion_new,
  gist_detail, gist_edit, gist_new, activity, stars, organizations, milestones, milestone_new, pr_commits, project,
  admin_settings, sso_settings, login, register, verify_email (~25)
- Minor drift: everything else (~61). Major drift: none, except the account_settings Appearance section (native
  selects vs real SelectMenu with swatches + Chroma preview).

## Systemic drift causes

1. Avatar initials: mocks draw two letters; real `components.Initials` gives one for one-word usernames. Several mocks
   draw avatars as `rounded-sm bg-accent` chips; real Avatar is `rounded-full bg-muted`.
2. Mocks paste base + caller classes side by side; real `withClass` twMerges. In mocks `w-full`/`bg-transparent`/
   `text-sm` win by stylesheet order → wrong widths in admin_users, admin_user, audit_log; totp code input is text-sm
   not text-2xl; invite/signup read-only email loses bg-muted.
3. Page shell gaps: releases*, wiki* mocks lack skip link, `main#main-content`, footer.
4. Links: shell.js "Your stars" → stars.html (real `/{user}?tab=stars`); "All repositories" → my_repositories (real
   `/{owner}?tab=repositories`); subnav count badges lack aria-label; account subnav counts missing.
5. "Details" links in checks mocks have target=_blank; real don't. Code dropdown min-w differs on PR tabs.
6. COVERAGE.md false claims: settings/org_settings/account_settings forms "submit and toast" — they all have
   `onsubmit="return false"` so nothing toasts; draft/pre-release releases and private-issue list badge ARE mocked;
   index.html routes wrong for contributors (/graphs/contributors), dependencies (/network/dependencies),
   my_repositories (/repos); raw.html unlisted.
7. Missing from COVERAGE: pull-mirror settings UI, pending transfer state, ⌘K command palette, org ?tab=people/
   repositories, profile README CTA, home LoadWarnings, issue template picker step, many PR diff error states.

## MOCK-ONLY (mock has it, real doesn't — candidates to build)

- issues list: priority pill + comment count per row (data already exists; account_issues passes both).
- Text-filter "no matches" empty state on /issues, /pulls, /repos, /attention (real leaves an empty bordered box).
- new_organization: live URL slug preview.
- milestone_detail: header/breadcrumb/title update after due-date/title edit (real goes stale).
- pull_new: live "Comparing X → Y" sentence.
- Toasts: fork done, import done, webhook "Redelivery queued" (real 202 with no feedback), admin reset link issued.
- Archived banner on repo settings page.
- line-comment delete button with type=button + aria-label (mock better than real).
- repo.html "N tags" deep link to #tags-list.

## Real-app bugs / UX problems found

- Merge box (merge + Close buttons) renders for any viewer, no CanWrite check; its Close has no confirm.
- No Approve / Request changes UI on PR page; auto-merge + convert-to-draft only in stale fragment; apply-suggestion
  route has no UI.
- /issues never marks private issues; /pulls shows drafts as Open.
- issues.templ advertises label:/milestone:/author: filters the handler doesn't support; placeholder says is:open on
  Closed tab. Repo issue + PR lists have no pagination; PR list has no search/filters.
- pull_new "Suggested from the files changed" shows all reviewers; default head can equal base.
- htmx refresh fragments use old markup: SSH key Delete has NO confirm after a refresh; tokens/admin invitations/refs
  rows restyle after an action.
- Discussion actions reload regardless of status → silent failures. Gist errors use window.alert; gist stars/forks
  always 0; copy promises revision history that doesn't exist.
- Broken a11y names: release_detail aria-labelledby="rel-title" points at nothing; milestone due-date input unlabeled;
  status icons glyph-only; dependency headings h1→h3; custom selects in repo_new lack keyboard handling; wiki reorder
  drag-only; SSO/profile banners lack role; account delete confirm input unlabeled.
- Signed-out repo header hides owner/repo + visibility. No global search below md. Mobile header wraps owner/repo
  names onto two lines; repo subnav tab labels wrap ("Pull / requests"). Notification badge shows "1492" uncapped.
- New file loses typed content on error (bare http.Error). Blob Copy copies line numbers, no feedback. Blame deep-link
  has no highlight. Topic page double container + always-on "Next". Code search shows raw ts_rank and says "public".
- Copy inconsistency: Title Case vs sentence case ("Pull Requests", "Audit Log"), unpluralized counts ("1 accounts",
  "1 reviewers"), lowercase "open" badge on detail vs "Open" in lists.
- Low-contrast label chips for light label colours (e.g. "enhancement" cyan on PR sidebar is nearly invisible).
- Superadmin gets 403 on other users' repo settings and org settings.

## Screenshots

Taken in the audit session's scratchpad and not kept. Re-create them with the harness in [spec.md](./spec.md).

## Wave 9 re-score (2026-12-14)

Real app at origin/main `1b30b181` (wave 8: tickets 79–98, #383–#390), desktop 1440 × 900, light then dark, on a
throwaway server seeded with `cz-admin seed --users 12 --orgs 2 --repos 10`. 145 states per theme: wave 7's 128 plus 17
new ones (hunk expanders before and after a click, the review dialog open, the New branch and Delete branch dialogs,
a failed job selected, a seeded run with a log, new-file Preview changes and Upload, a gist named `.md`, the board's move
menu, verify-email signed in, a 404, admin Runners, admin delete with the name typed, code search with hits, search with
an unknown `type`). The Playwright context had clipboard permission, so copy feedback is real. Evidence for the tickets
is in [`evidence/wave-9/`](./evidence/wave-9/).

One reviewer this time (Claude Opus 5.5) saw all 290 shots, light and dark side by side. Waves 2–7 used two reviewers,
so the dimension mean below is not a like-for-like trend point. The page table is: the same reviewer scored wave 7's own
captures (still on disk) for each area, so its deltas compare like with like.

### Dimensions

| Dimension                | Wave 7 mean (Claude, Codex) | Wave 9 | Δ     |
| ------------------------ | --------------------------- | ------ | ----- |
| Visual design            | 8.63 (8.5, 8.75)            | 8.75   | +0.12 |
| Information architecture | 8.25 (8.0, 8.5)             | 8.75   | +0.50 |
| Interaction & feedback   | 8.13 (8.0, 8.25)            | 8.75   | +0.62 |
| Empty / error / edge     | 8.25 (8.0, 8.5)             | 8.5    | +0.25 |
| Accessibility            | 7.88 (7.5, 8.25)            | 8.5    | +0.62 |
| Content & microcopy      | 8.25 (8.0, 8.5)             | 8.5    | +0.25 |
| Dark mode                | 8.63 (8.5, 8.75)            | 8.75   | +0.12 |
| Feature completeness     | 8.5 (8.5, 8.5)              | 8.5    | 0     |
| **Overall**              | **8.31**                    | **8.63** | **+0.32** |

Still short of 9.5 on every dimension. What holds Edge and Content back is data that is wrong rather than unpolished
(tickets 99–102), plus the form and count consistency the wave 8 tickets didn't reach (103, 107).

### Pages

Wave 7 is this reviewer's score of the wave 7 capture for the same area.

| Page or area                                       | Wave 7 | Wave 9 | Δ     | What moved it                                                            |
| -------------------------------------------------- | ------ | ------ | ----- | ------------------------------------------------------------------------ |
| Dashboard: home, activity, attention               | 8.5    | 9.0    | +0.5  | Counts explained (81), heatmap day labels and legend (93)                |
| Notifications                                      | 8.0    | 8.0    | 0     | Bell 99+ against 75 unread, as in wave 7 (107)                           |
| Profile, stars, my repositories                    | 8.25   | 8.75   | +0.5  | Owned vs shared, Stars count (81)                                        |
| Account settings                                   | 8.5    | 8.75   | +0.25 | Section order, token and packages empty states (92, 97)                  |
| Repository home, tree, blob                        | 8.5    | 8.25   | −0.25 | Wrong last commit per file on a history with a merge (99)                |
| Blame                                              | 8.25   | 8.5    | +0.25 | Small text raised (91)                                                   |
| Commits and commit                                 | 8.25   | 8.75   | +0.5  | Copy tick on rows (84), diff gutters (88); "−0" remains (108)            |
| Insights: pulse, contributors, dependencies        | 8.25   | 8.5    | +0.25 | Legends, manifest names (93); tie order flips (100)                      |
| Branches and tags                                  | 7.75   | 9.0    | +1.25 | Default pinned, New branch dialog, named Delete (96)                     |
| File editors: new and edit file                    | 8.25   | 9.0    | +0.75 | One tab strip, Preview changes, Upload tab (95), form footer (85)        |
| Issues: list, detail, new, edit                    | 8.25   | 9.0    | +0.75 | Title error at the title (79), form footer (85)                          |
| Milestones                                         | 8.25   | 8.5    | +0.25 | Overdue and card polish (87)                                             |
| Pull request list and new pull request             | 8.0    | 8.25   | +0.25 | Disabled reason (85); unknown head branch (104), tab count (107)         |
| Pull request conversation and merge box            | 8.0    | 9.0    | +1.0  | One status per fact, Update branch in its row, no-checks line (88)       |
| Pull request files and review                      | 7.75   | 8.75   | +1.0  | Gutters, Resolve conversation, hunk expanders (88); expander labels (105)|
| Actions: list, run, statuses                       | 7.75   | 8.75   | +1.0  | Job detail empty state, wider graph stages (80)                          |
| Discussions                                        | 8.25   | 8.5    | +0.25 | Closed-state wording (89); reply timestamps (108)                        |
| Projects                                           | 8.0    | 8.25   | +0.25 | Move menu, wrapping cards (87); list progress label wrong (102)          |
| Wiki                                               | 8.5    | 8.75   | +0.25 | Delete in a menu, naming hint (95)                                       |
| Releases                                           | 8.25   | 8.75   | +0.5  | Attached files and source archives (89); body h1 on detail (108)         |
| Gists                                              | 8.25   | 8.5    | +0.25 | Markdown tools by extension, private default (95); line count (101)      |
| Organizations and teams                            | 8.0    | 8.75   | +0.75 | Invite people, empty overview action, team links (92)                    |
| Search, code search, palette, topic                | 8.0    | 8.75   | +0.75 | Repository and line numbers on hits, help lines (94); stop words (106)   |
| Admin: settings, users, user, audit log, SSO, mode | 7.75   | 9.0    | +1.25 | Admin mode tab, side menu, delete gated, audit filters (82, 83)          |
| Sign-in and recovery                               | 7.75   | 9.0    | +1.25 | No-contact box, dead-link pages, Create account (90)                     |
| Repository and organization settings               | 8.25   | 8.75   | +0.5  | Rename consequences, Invite people (92, 97)                              |
| New repository, import, fork                       | 8.25   | 8.5    | +0.25 | Import starts private (97); import and fork footers (103)                |

### Wave 8 fixes

Each wave 8 ticket's own states were checked in both themes. All hold except where noted.

| #   | Holds | Seen in                                                                                   |
| --- | ----- | ----------------------------------------------------------------------------------------- |
| 79  | yes   | `issue-edit-error`: labelled Title, red border, "Title is required." under it              |
| 80  | yes   | `actions-run-failed-job`: "No steps or output were stored for this job." and the re-run hint; the long job name still truncates in the graph, with a `title` |
| 81  | partly | `home`, `my-repositories`, `stars`, `attention` hold; the projects-list wording it added is wrong (regression, 102) |
| 82  | yes   | `admin-*`: Admin mode tab, settings side menu, "apply immediately", reason label, Delete enabled only once the name is typed |
| 83  | yes   | `audit-log`, `admin-audit-log-*`: Time (UTC), calendar fields, chevrons, filtered empty state with Clear filters |
| 84  | yes   | `repo-commits-copied-viewport`, `pull-conflicts-copied-viewport`: tick on the copy button with clipboard permission |
| 85  | partly | holds on the forms it touched; import, fork, release, gist and wiki footers missed (103) |
| 86  | yes   | dialogs: grey scrim in dark; board cards on `bg-secondary`; chips read as shapes          |
| 87  | yes   | `project-board`, `project-card-move-menu`: word wrap, Move to column menu, "· Overdue"     |
| 88  | yes   | `pull*`: no BLOCKED strip on Conversation, Update branch in its row, "No checks configured", Resolve conversation, two gutters, Viewed state; expanders work (105 for labels) |
| 89  | yes   | `release`, `releases`, `issue-closed`: Attached files and Source archives, author line, closed wording |
| 90  | yes   | `forgot-password`, `invite`, `finish-sign-up`, `verify-email*`, `register-invalid`          |
| 91  | yes   | no text under 12 px in any shot; placeholders legible in both themes                       |
| 92  | yes   | `org-profile`, `org-people`, `org-team`, `settings-tokens`, `settings-packages`             |
| 93  | yes   | heatmaps, `pulse`, `contributors`, `dependencies`, `repo-dependencies`, `topic`             |
| 94  | yes   | `code-search-hits`, `search`, `command-palette`                                            |
| 95  | yes   | `new-gist-markdown`, `new-gist`, `new-file-preview`, `new-file-upload`, `new-release`, wiki pages |
| 96  | yes   | `refs`, `refs-new-branch-dialog`, `refs-delete-branch-dialog`                              |
| 97  | yes   | `repo-settings`, `org-settings`, `sso-settings`, `repo-import`, `account-settings`         |
| 98  | not checked | screenshots only; the keyboard path wasn't driven in this capture                  |

Regressions: one, ticket 102 (from 81 in #388). Nothing else looks worse than the wave 7 capture.

### Tickets and branches

Tickets 99–108, all `ready-for-agent`, grouped into four branches by the code they touch. The branches don't share
files and can run in parallel.

| Branch                           | Tickets            | What                                                                  |
| -------------------------------- | ------------------ | --------------------------------------------------------------------- |
| `fix/wave-9-data-accuracy`       | 99, 100, 101, 102  | Last commit per path, contributor tie order, gist line count, project progress label |
| `fix/wave-9-forms-and-content`   | 103, 108           | Form footers ticket 85 missed; timestamps, "−0", release body headings |
| `fix/wave-9-pr-compare-and-diff` | 104, 105           | Unknown head branch on new pull request; labelled hunk expanders       |
| `fix/wave-9-search-and-counts`   | 106, 107           | Stop words and unknown `type` in search; bell and pull request tab counts |

### Not tickets

- Seed artefacts: "0s" durations and "Not assigned" runners on seeded runs, every issue "opened 1 minute ago", code
  search finding nothing for "func" (the seed's code says `function`, and the match is by whole word).
- Kept from wave 7's list: no word beside a failed run's icon in the Actions list, commit history's pager without a
  total, the admin pages linked from the user menu.
- `repo-milestones-closed` still shows the Open tab: the seed has no closed milestone. `repo-settings-selects` shows the
  closed control.
- Small things judged below the bar for a ticket: the organization page has Settings twice (header button and tab row),
  team breadcrumbs use "/" where repository breadcrumbs use "·", login says "Invalid credentials", three wordings for a
  dead link ("isn't valid", "is no longer valid"), Reopen issue is a filled green button beside a filled Comment.

### Harness

Wave 7's scripts, reused from its scratchpad with the seed names remapped: `capture.js` (clipboard permission added),
`extras.js` (17 states added; `explore-selects` now uses `type=repos`), `global-setup.js`, `setup2.js` (demo pull
requests on `sturdy-vault`, plus a 120-line file edited at lines 10 and 70 for the expanders), `setup3.js` (team Core),
`enrich.sql` (run 8's jobs: success, failure, skipped, and a cancelled job with a 52-character name; the `v1.0.0` body
with `##`, `###` and `#`). Database `czui9` in a throwaway `postgres:18-alpine` container on port 5619, server on 18931,
built with `make setup-tailwind download-mermaid download-htmx build-css build-backend build-cli` (`main.css` 111,670
bytes). Server and Playwright ran in one foreground call per theme. Container and scratchpad removed afterwards.


## Wave 10 re-score (2026-12-15)

Real app at origin/main `6ef1050e` (tickets 99–118, #392–#401), desktop 1440 × 900, light then dark, on a throwaway
server seeded with `cz-admin seed --users 12 --orgs 2 --repos 10`. 161 states per theme: wave 9's 145 (re-added, since
its harness copy was gone) plus 16 for tickets 99–118 (the retry message, a missing base branch, an empty repository
on New pull request, a stop-word search, a single-letter search, a 0/0 contributor, an add-only commit, a directory
listing on a repository with merges, the pull request commit list, the account Pull requests count, the New gist and
New wiki page footers, the bell, and Pulse with a zero-line contributor). The screenshots are not kept in the
repository; the tickets cite shot names from this capture.

Two independent reviewers saw all 322 shots, as in waves 2–7: Codex (GPT-6.1 Sol, high) in one run, and Claude (Sonnet
5.5, medium) in four shards of about 41 states, because a single Claude run opened 9 of 161 states and was discarded.
Neither was told earlier scores. The Claude column is the mean of its four shards; each page area is the mean of the
shards that covered it. Each reviewer scored every dimension and every page area.

### Dimensions

Wave 9 had one reviewer (Claude Opus 5.5), so its column is not a like-for-like point; wave 7 is the last two-reviewer
capture. The mean fell 0.17 from wave 9 and rose 0.15 from wave 7. The reviewers are new sessions each wave, so read the
trend over waves 7 and 10, which share reviewer types: Claude 8.13 → 8.38, Codex 8.50 → 8.53.

| Dimension                | Wave 7 mean | Wave 9 (one reviewer) | Claude | Codex | Wave 10 mean | Δ wave 9 | Δ wave 7 |
| ------------------------ | ----------- | --------------------- | ------ | ----- | ------------ | -------- | -------- |
| Visual design | 8.63 | 8.75 | 8.56 | 8.75 | 8.66 | -0.09 | +0.03 |
| Information architecture | 8.25 | 8.75 | 8.44 | 8.50 | 8.47 | -0.28 | +0.22 |
| Interaction & feedback | 8.13 | 8.75 | 8.25 | 8.50 | 8.38 | -0.38 | +0.24 |
| Empty / error / edge | 8.25 | 8.50 | 8.25 | 8.75 | 8.50 | +0.00 | +0.25 |
| Accessibility | 7.88 | 8.50 | 8.06 | 8.25 | 8.16 | -0.34 | +0.28 |
| Content & microcopy | 8.25 | 8.50 | 8.50 | 8.75 | 8.62 | +0.12 | +0.38 |
| Dark mode | 8.63 | 8.75 | 8.88 | 8.50 | 8.69 | -0.06 | +0.06 |
| Feature completeness | 8.50 | 8.50 | 8.12 | 8.25 | 8.19 | -0.31 | -0.31 |
| **Overall** | **8.31** | **8.63** | **8.38** | **8.53** | **8.46** | **-0.17** | **+0.15** |

No dimension is at 9.5. Accessibility is lowest again (8.16) and Feature completeness fell back with Claude's view (8.12),
while Content moved up (+0.38 on wave 7). The wave 9 findings were mostly data that was wrong (99–102) and consistency
the wave 8 tickets missed (103, 107); those are fixed. What costs points now is the same kind of cross-screen
inconsistency one level down: duplicated controls, the disabled-button style, copy and count wording, and error
messages shown two or three times (tickets 119–137).

### Pages

Wave 7 and wave 9 are the wave 9 audit's single-reviewer scores. Δ is against wave 9, so it mixes reviewers; the
Claude and Codex columns are the like-for-like data for the next wave.

| Page or area | Wave 7 | Wave 9 | Claude | Codex | Wave 10 mean | Δ wave 9 | What moved it |
| ------------ | ------ | ------ | ------ | ----- | ------------ | -------- | ------------- |
| Dashboard: home, activity, attention | 8.50 | 9.00 | 8.50 | 8.50 | 8.50 | -0.50 | Activity rows read "opened #N" for issues and pull requests; names wrap mid-word (132) |
| Notifications | 8.00 | 8.00 | 8.12 | 8.50 | 8.31 | +0.31 | Bell and inbox agree at 78 (107); no per-row actions (feature) |
| Profile, stars, my repositories | 8.25 | 8.75 | 8.25 | 8.75 | 8.50 | -0.25 | Heatmap legend cramped (133); no unstar or sort (feature) |
| Account settings | 8.50 | 8.75 | 8.38 | 9.25 | 8.81 | +0.06 | Strongest area for Codex (9.25); long flat sidebar |
| Repository home, tree, blob | 8.50 | 8.25 | 8.50 | 9.00 | 8.75 | +0.50 | Last commit per file correct after a merge (99); Codex 9.0 |
| Blame | 8.25 | 8.50 | 7.75 | 8.75 | 8.25 | -0.25 | No commit message in the row (Claude 7.75) |
| Commits and commit | 8.25 | 8.75 | 8.38 | 8.75 | 8.56 | -0.19 | "−0" gone (108); copy tick has no text (123) |
| Insights: pulse, contributors, dependencies | 8.25 | 8.50 | 8.00 | 8.25 | 8.12 | -0.38 | Zero-line contributor shows a dash (115); Pulse range label, legend (133) |
| Branches and tags | 7.75 | 9.00 | 7.75 | 8.50 | 8.12 | -0.88 | Delete is a word on branches and an icon on tags (137); no ahead/behind (feature) |
| File editors: new and edit file | 8.25 | 9.00 | 8.12 | 8.50 | 8.31 | -0.69 | Preview changes and Upload hold; tall form for short edits |
| Issues: list, detail, new, edit | 8.25 | 9.00 | 8.38 | 8.50 | 8.44 | -0.56 | Edit leaves a live comment composer (127) |
| Milestones | 8.25 | 8.50 | 8.12 | 8.75 | 8.44 | -0.06 | Two Edit buttons (124); Closed tab not captured |
| Pull request list and new pull request | 8.00 | 8.25 | 8.25 | 9.00 | 8.62 | +0.38 | Missing branch is named (104); one error shown 2–3 times, no Retry (120) |
| Pull request conversation and merge box | 8.00 | 9.00 | 9.00 | 8.50 | 8.75 | -0.25 | Blocker shown below the timeline (119); Claude 9.0, Codex 8.5 |
| Pull request files and review | 7.75 | 8.75 | 8.62 | 9.00 | 8.81 | +0.06 | Labelled expanders (105); review-dialog hint (121) |
| Actions: list, run, statuses | 7.75 | 8.75 | 8.25 | 8.75 | 8.50 | -0.25 | Job name truncates (136); log has no failure marker |
| Discussions | 8.25 | 8.50 | 8.25 | 8.50 | 8.38 | -0.12 | Two Edit buttons (124); no search |
| Projects | 8.00 | 8.25 | 8.50 | 8.25 | 8.38 | +0.12 | Progress label matches the board (102); grip is the menu trigger (126) |
| Wiki | 8.50 | 8.75 | 8.25 | 8.75 | 8.50 | -0.25 | Footers match (114); no history or attribution (feature) |
| Releases | 8.25 | 8.75 | 8.25 | 9.00 | 8.62 | -0.12 | Headings shifted (108); duplicate "Latest" and Edit (124) |
| Gists | 8.25 | 8.50 | 8.25 | 8.75 | 8.50 | +0.00 | 3 lines for a 3-line file (101); raw hex id in breadcrumb (131) |
| Organizations and teams | 8.00 | 8.75 | 8.50 | 8.75 | 8.62 | -0.12 | Settings twice, Leave as heavy as Settings (124, 125) |
| Search, code search, palette, topic | 8.00 | 8.75 | 8.42 | 8.25 | 8.33 | -0.42 | Single letters match (106); overview overweights Issues (134) |
| Admin: settings, users, user, audit log, SSO, mode | 7.75 | 9.00 | 8.38 | 9.00 | 8.69 | -0.31 | Runners show raw keys (129); strongest for Codex (9.0) |
| Sign-in and recovery | 7.75 | 9.00 | 8.42 | 9.00 | 8.71 | -0.29 | Dead ends name no contact (128) |
| Repository and organization settings | 8.25 | 8.75 | 8.38 | 9.25 | 8.81 | +0.06 | Rename is a dashed disabled button (125); Codex 9.25 |
| New repository, import, fork | 8.25 | 8.50 | 8.75 | 8.75 | 8.75 | +0.25 | Footers match (103); fork shows no source (131) |

### Wave 9 tickets (99–118)

Each ticket's own states were checked in both themes (non-visual tickets by their tests and the code).

| #   | Holds | Seen in |
| --- | ----- | ------- |
| 99  | yes | `tree-merge-history`: `.gitignore` says "Initial commit" and `README.md` "Document encode batch", the same as `git log -1 -- <path>` on the bare repository (3 merges in history) |
| 100 | yes | `contributors-zero-lines`: three authors with one commit each in username order |
| 101 | yes | `gist`: "3 lines · 29 B" for a 3-line file |
| 102 | yes | `projects`: "2 of 8 in Done", the board's Done column |
| 103 | yes | `new-release`, `fork`, `repo-import`, `new-repo`: primary first, ghost Cancel, left aligned, "* Required" above the rule |
| 104 | yes | `pull-new-compare`, `pull-new-missing-base`: "There's no branch … in this repository", the select marked "(missing)", Create disabled with the reason |
| 105 | yes | `pull-files-expanders`, `pull-files-expanded-viewport`: "6 hidden lines", "20 more lines"; the hunk header stays on one row per gap (wording: 121) |
| 106 | yes | `search-single-letter-repos`: "a" finds 3 repositories, 76 issues; `search-unknown-type` shows All. A search of only "the" finds nothing, because the stored vector drops it (copy: 134) |
| 107 | partly | The bell and the inbox both say 78, and the repository tab matches its list. The account Pull requests count (1) still differs from its default list (4) (ticket 122) |
| 108 | yes | `commit-add-only`: "+120" with no "−0"; `pull-commits-day-groups`; `release` shifts the body's `#` so it renders one step above its `##` siblings |
| 109 | yes | non-visual: the bell query was measured and needed no change (ticket comment) |
| 110 | yes | non-visual: search ranking was measured and needed no change (ticket comment) |
| 111 | yes | non-visual: four store tests, none exposed a bug (#400) |
| 112 | yes | `pull-new-listing-failed`: "Couldn't list branches, try again." with the directory moved away mid-request; no Retry control (ticket 120) |
| 113 | yes | non-visual: `const highlightTime` in `internal/markdown/markdown.go` |
| 114 | yes | `new-gist`, `edit-gist`, `new-wiki-page`, `edit-wiki-page`: same footer as New repository |
| 115 | yes | `contributors-zero-lines`: an em dash for 0/0 |
| 116 | yes | `contributors`, `pulse`: one tie order |
| 117 | yes | non-visual: the 100k-commit benchmark is in the ticket's comment; it led to 118 |
| 118 | yes | `tree-merge-history`, `tree-subdir`: the listing loads; the top-level dates match native git |

Regressions: none. Ticket 107 is the only partial, and its gap is the account page it asked to check.

Ticket 98's keyboard pass, skipped in wave 9, was run on a pull request with `long.txt` (two edits 60 lines apart),
unified and split. Enter on "Show 6 hidden lines" put focus on the first revealed row; Enter on "Show 20 more lines
below" kept focus on that control (or on its replacement, "Show 13 hidden lines"); the click that revealed the last of
a gap put focus on the first revealed row. Focus never reached `<body>`. Ticket 98 holds.

### Tickets and branches

Tickets 119–137, all `ready-for-agent`, in six branches by the code they touch. The branches don't share files, except
that 120 and 125 both change the disabled button style: 125's component change goes first.

| Branch | Tickets | What |
| ------ | ------- | ---- |
| `fix/wave-10-pull-requests` | 119, 120, 121, 122 | Blocker on Conversation, one message on New pull request, review hint and expander words, account PR count |
| `fix/wave-10-controls-and-feedback` | 123, 124, 125, 126 | Copy confirmation text, duplicated controls, disabled and destructive weight, project card controls |
| `fix/wave-10-content-and-forms` | 127, 128, 129, 130, 131 | Issue edit composer, dead-end copy, admin Runners and mode, empty states, gist and fork context |
| `fix/wave-10-dashboard-insights-search` | 132, 133, 134 | Activity wording, heatmap and Pulse labels, search overview |
| `fix/wave-10-colour-parity` | 135 | Mention and label chip colours in both themes |
| `fix/wave-10-actions-and-refs` | 136, 137 | Run page job names and log, branches and tags consistency |

### Feature gaps

Not polish; each is a candidate for `/to-spec`. Ranked by how often reviewers named it and how much a user loses without it.

1. **Browser conflict resolver.** A blocked pull request offers copy-and-paste commands only (raised in waves 6 and 7;
   not raised this wave, and unchanged).
2. **CI log viewer.** Step grouping, search, line links, timestamps, ANSI colour and failure jump; ticket 80 and 136 only
   cover the empty detail and the markers.
3. **Pull request list readiness and filters.** Rows show title, number and time with no review state, checks, branch or
   labels (`my-pulls`), and the list has no readiness or review filters.
4. **Notification triage.** Per-row mark-read and save, repository and reason filters, search (both reviewers).
5. **Branch and history context.** Branch rows with last commit and ahead/behind, branch search; commit history
   author, date and message filters, merge markers, and a changed-file outline and patch download on a commit.
6. **Cross-fork compare.**
7. Smaller candidates: issue templates and a Closed-as-not-planned reason; project board filters; user invite and
   create in Admin; dependency advisories and registry links; wiki history, attribution and search; discussion search
   and threading; release asset counts and a version index; multi-file upload; Follow; stars management.

### Not tickets

- Harness gaps seen by the reviewers: `bell-menu` shows no open menu (a hover, not a click, on the bell), `issues-bulk-menu`
  shows the bar and not the opened menu, `discussion-answers` and `actions-filters` equal their parent pages,
  `org-settings-selects`, `repo-settings-selects` and `tree-merge-history` equal their parents (select menus are closed
  controls; the last is deliberate), `project-detail-board` and `project-detail-cards` equal `project-board`,
  `repo-milestones-closed` shows Open (the seed has no closed milestone), `reset-password` is the invalid-link state.
- Codex's top finding (the Reopen issue and Squash and merge labels vanish in dark mode) is not real: both labels are
  visible in `issue-closed` and `pull-unresolved-threads` at full size.
- Seed artefacts: "0s" durations and "Not assigned" runners on seeded runs, every comment dated today, a search for
  "tracker" finding no issues (the phrase is only in project cards).
- Kept from earlier lists: commit history's pager without a total, the admin pages linked from the user menu, no word
  beside a failed run's red cross.
- Both reviewers called the dark scrim (grey over black) flat, though ticket 86 chose it; Claude's shard found the light
  scrim a flat wash as well. Left as is; revisit only if a third reviewer repeats it.
- Small and subjective, below the bar for a ticket: sparse wiki list order, "Comparing a → b" text kept above the
  compare error, 12 px footer text, Home shown twice on the wiki, the unlabelled "..." menus, no Apply button on
  filters that apply on change.

### Harness

Wave 7's copy under a new identity: database `czui10` in the throwaway `czui-pg-w10` (port 5620), server on 18941,
cookie `cz_w10_token`. Built with `make setup-tailwind download-mermaid download-htmx build-css build-backend build-cli`
(Tailwind v4.3.5, `main.css` 111,864 bytes, equal to the fresh build) before `go build`. Seed drift: every name had
changed (no `swift-tracker` or `sturdy-quill`), so the demo repository is `siteadmin/clever-orbit` (branches for the
conflict, draft, behind and expander pull requests, `long.txt`, an empty commit); `frosty-widget` is the busy repository
with 3 merges; discussions live only in the private `northwind-dev` organization, so the discussion fixture falls back
to it. Data edits: run 6's jobs (success, failure, skipped, a cancelled job with a 52-character name), the `v1.0.0`
body with `##`, `###` and `#`, three Bundler dependencies on `clever-orbit`, a 0/0 `contributor_week_stats` row for
`ines-novak`, `siteadmin` as writer on four repositories (the review button and the card menu need write), pull request 1
on `clever-orbit` re-authored to `ines-novak` for the review dialog, and an empty repository `empty-demo`. The branch
listing failure is made by renaming `clever-orbit.git` for the length of one compare request. Search type fix: `type=repos`.
Server and Playwright ran in one foreground call per theme, light then dark. Container, servers and scratch directories
were removed afterwards.

## Wave 11 re-score (2026-12-18)

Real app at origin/main `37c74727` (#410–#418) plus the tracker commit, on a throwaway server seeded with `cz-admin
seed --users 12 --orgs 2 --repos 10`, at 1440 × 900, 820 × 1180 and 390 × 844, light and dark. 208 states per width and
theme (1,248 shots): wave 10's 161, plus 47 for #410–#417 (conflict resolver, branch and cross-fork compare and the
cross-fork new pull request; the log viewer's search and failure view; `is:ready` and `ci:failing` lists, the Checks and
Status menus, a saved notification, the Reason menu and a filtered search; board filters by menu and by `#q=`; wiki
history, a revision and search with and without hits; the release index; a not-planned issue, the closed list's
reason, the template chooser from `config.yml` and a template form, the close-reason dialog; discussion search,
threaded replies and `?reply_to=`; branch context, history filters and merges only, a commit outline, multi-file upload
and the branch picker; admin users with the two-factor filter, Invite and New user dialogs; Follow and Following; Stars
search with and without hits; and three pages with JavaScript disabled plus the closed-tab search hint). The screenshots
are not kept in the repository; tickets cite state names from this capture.

Two independent reviewers, as in wave 10: Codex (GPT-6.2 Sol, high) over all 208 states in one run, and Claude (Sonnet
5.5, medium) in five shards of about 42 states. Each saw a light/dark pair at 1440 and a four-panel strip (820 and 390,
both themes) per state, 416 images. Neither was told earlier scores. The Claude column is the mean of its five shards,
and each page area the mean of the shards that covered it. Both also gave a tablet and phone score, kept out of the
overall mean so it stays comparable.

### Dimensions

The scores are for origin/main before this wave's tickets (138–147). The drop is the new widths: wave 10 scored 1440
only, and most findings this wave are at 820 and 390 (the tablet and phone score is 7.15). At 1440 the reviewers'
findings are the same kind as wave 10's, and Feature completeness rose with #410–#417.

| Dimension | Wave 10 mean | Claude | Codex | Wave 11 mean | Δ wave 10 |
| --------- | ------------ | ------ | ----- | ------------ | --------- |
| Visual design | 8.66 | 8.30 | 8.00 | 8.15 | -0.51 |
| Information architecture | 8.47 | 8.20 | 7.75 | 7.97 | -0.50 |
| Interaction & feedback | 8.38 | 8.00 | 8.00 | 8.00 | -0.38 |
| Empty / error / edge | 8.50 | 8.00 | 8.00 | 8.00 | -0.50 |
| Accessibility | 8.16 | 7.80 | 7.50 | 7.65 | -0.51 |
| Content & microcopy | 8.62 | 8.25 | 8.00 | 8.12 | -0.49 |
| Dark mode | 8.69 | 8.45 | 8.50 | 8.47 | -0.21 |
| Feature completeness | 8.19 | 8.15 | 8.50 | 8.32 | +0.13 |
| **Overall** | **8.46** | **8.14** | **8.03** | **8.09** | **-0.37** |
| Tablet and phone layout (not in the mean) | — | 7.55 | 6.75 | 7.15 | — |

No dimension is at 9.5. Accessibility is lowest again (7.65), mostly clipped controls and hidden overflow on phones;
Dark mode holds best (8.47).

### Pages

| Page or area | Wave 10 | Claude | Codex | Wave 11 mean | Δ wave 10 | What moved it |
| ------------ | ------- | ------ | ----- | ------------ | --------- | ------------- |
| Dashboard: home, activity, attention | 8.50 | 8.25 | 8.00 | 8.12 | -0.38 | Dashboard repository table clipped at 390 (143); heatmap months collide on phones |
| Notifications | 8.31 | 7.50 | 6.75 | 7.12 | -1.19 | Titles cut to a word at 820 and 390 (140); filtered tab counts read 0 |
| Profile, stars, my repositories | 8.50 | 7.83 | 8.00 | 7.92 | -0.58 | Heatmap squeezed at 390; Stars empty state ignores the search (146) |
| Account settings | 8.81 | 8.25 | 8.25 | 8.25 | -0.56 | Section strip clipped at 390 (139) |
| Repository home, tree, blob | 8.75 | 8.17 | 8.00 | 8.09 | -0.66 | Tree sidebar gone on phones; blob toolbar clips Delete at 390 |
| Blame | 8.25 | 7.75 | 6.50 | 7.12 | -1.12 | Commit column takes the phone width (144); Codex 6.50 |
| Commits and commit | 8.56 | 8.50 | 8.00 | 8.25 | -0.31 | History filters and outline land; outline collapses to a bare header at 390 |
| Insights: pulse, contributors, dependencies | 8.12 | 7.88 | 7.75 | 7.81 | -0.30 | Pulse captions spill at 820; sparkline reads as broken |
| Branches and tags | 8.12 | 7.92 | 8.50 | 8.21 | +0.09 | Ahead/behind lands (#415); orphan "commits" word, a red Delete per row |
| File editors: new and edit file | 8.31 | 8.00 | 8.25 | 8.12 | -0.19 | Multi-file upload lands (#415); toolbar clipped at 390 (145) |
| Issues: list, detail, new, edit | 8.44 | 8.25 | 8.25 | 8.25 | -0.19 | Close reason and templates land (#414); metadata below the composer on phones |
| Milestones | 8.44 | 8.50 | 8.75 | 8.62 | +0.19 | Unchanged; strongest area for Codex (8.75) |
| Pull request list and new pull request | 8.62 | 8.08 | 7.75 | 7.92 | -0.70 | Readiness and checks filters land (#412); Checks menu off-screen at 820 (142) |
| Pull request conversation and merge box | 8.75 | 8.12 | 8.25 | 8.18 | -0.57 | Resolver lands (#410); "Ready to merge" green while behind with open threads |
| Pull request files and review | 8.81 | 8.12 | 8.00 | 8.06 | -0.75 | Diff lines clip at 390; review hint reads as an error before any action |
| Actions: list, run, statuses | 8.50 | 7.88 | 7.25 | 7.56 | -0.94 | Log viewer lands (#411); job graph a letter per line on phones (141) |
| Discussions | 8.38 | 8.33 | 8.25 | 8.29 | -0.09 | Search and threads land (#414); search scope unexplained |
| Projects | 8.38 | 8.00 | 7.50 | 7.75 | -0.63 | Board filters land (#412); one column at a time on phones, no stage picker |
| Wiki | 8.50 | 8.25 | 8.00 | 8.12 | -0.38 | History and search land (#413); search results repeat the title as a slug |
| Releases | 8.62 | 8.17 | 8.50 | 8.34 | -0.28 | Version index lands (#413); draft shown as "Released" in the repository sidebar |
| Gists | 8.50 | 8.25 | 8.25 | 8.25 | -0.25 | Comments post without JavaScript (138) |
| Organizations and teams | 8.62 | 7.75 | 7.75 | 7.75 | -0.87 | Two clipped tab rows on org settings at 390 (139) |
| Search, code search, palette, topic | 8.33 | 8.33 | 7.75 | 8.04 | -0.29 | Code search's own tab off-screen at 390 (139); "Code counted on open" jargon |
| Admin: settings, users, user, audit log, SSO, mode | 8.69 | 8.25 | 7.75 | 8.00 | -0.69 | Invite and create land (#416); tables clipped at 390, audit log unreachable (143) |
| Sign-in and recovery | 8.71 | 8.62 | 8.00 | 8.31 | -0.40 | Dead ends when mail and a recovery contact are both missing |
| Repository and organization settings | 8.81 | 8.12 | 8.00 | 8.06 | -0.75 | Settings strips clipped at 390 (139) |
| New repository, import, fork | 8.75 | 8.75 | 8.50 | 8.62 | -0.12 | Import help lands below Begin import at 390 |

### Findings

Both reviewers' top findings are the narrow widths. What both named, and what this branch fixes:

| # | Finding | States | Ticket |
| - | ------- | ------ | ------ |
| 1 | Tab strips hide the current tab and give no sign they scroll | `code-search`, `admin-mode-page`, `repo-settings`, `org-settings` at 390 and 820 | 139 |
| 2 | Notification titles cut to a word at 820 and 390 | `notifications`, `w11-notifications-*` | 140 |
| 3 | Job graph wraps job names a letter per line | `actions-run*` at 820 and 390 | 141 |
| 4 | Checks menu opens off the left edge at 820 | `w11-repo-pulls-checks-menu` | 142 |
| 5 | Admin and dashboard tables clipped, audit log unreachable | `admin-users`, `audit-log`, `home` at 390 | 143 |
| 6 | Blame's commit column takes the phone width | `blame` at 390 | 144 |
| 7 | Composer toolbar cut mid-icon | `new-issue`, `issue`, `new-pull`, `new-wiki-page` at 390 | 145 |
| 8 | Stars empty state ignores the search and offers no way on | `w11-stars-*` | 146 |
| 9 | Account lists lose Open and Closed on phones | `my-issues`, `my-pulls` at 390 | 147 |

Ticket 138 (Close, Reopen and gist comments without JavaScript) is the no-JavaScript work carried from #417, not a
re-score finding.

Named by one reviewer or by both but larger than polish, for the next wave:

- Phones: sidebar metadata (assignees, labels, milestone) below the composer and submit on issue and pull request
  forms; the file tree gone with no Files disclosure; blob toolbar cuts Delete; diff and log lines clip with no wrap
  default; the project board shows one column with no stage picker; the profile heatmap squeezes to slivers; the compare
  form wraps the base repository across its field at 820.
- Unchecked radios render as filled grey discs in dark (`w11-issue-close-reason-menu`, the filter menus).
- Notifications: a filtered search sets every tab count to 0 and offers no Clear in its empty state.
- Branch rows: a bare "commits" word and a red Delete on every row; no Compare or open pull request action.
- Merge box: green "Ready to merge" while the branch is behind and has unresolved threads (non-blocking by rule).
- The review dialog shows "A comment needs a summary." before any action.
- With JavaScript off every page renders dark, whatever the system theme (the theme bootstrap is a script; the `dark`
  class is the default).

### Feature gaps

Not polish; each is a candidate for `/to-spec`.

1. **Phone layouts for forms and code browsing.** Metadata above submit, a Files disclosure, wrapped diffs and logs,
   a board stage picker (both reviewers, all of the phone findings above that are not tickets).
2. **Unresolved review threads in the conversation timeline**, and a blocked or conflicting marker on list rows.
3. **Commit diff navigation**: per-file collapse, split view and a viewed toggle on commits, as on pull requests.
4. **Organization members**: roles, search, and a role on invites (admin invite has none either).
5. Smaller: a blank-issue choice when templates exist, a Pulse range switch, release row actions, branch protection
   and stale markers on Branches.

### Not tickets

- Harness gaps seen by the reviewers: `bell-menu` (hover, not click), `discussion-answers` (no answered discussion in
  the seed), `repo-milestones-closed` (no closed milestone), `w11-commits-filter-open` (the capture found no button to
  open), `repo-settings-selects`, `org-settings-selects`, `project-detail-board` and
  `project-detail-cards` equal their parents, as in wave 10. `new-file-upload` now redirects to the upload page and
  looks like `w11-upload-files`.
- Seed artefacts: "0h 00m" durations, every comment dated today, the `127.0.0.1:18951` URL in the statuses example (the
  server's base URL on the throwaway server).
- Kept from earlier lists: commit history's pager has no total; a failed run's red cross has no word; filters apply on
  change with no Apply button; the dark scrim.
- Small and subjective: 10–12px secondary text in admin cards, Search results repeating the wiki title as a slug, the
  "Code counted on open" tab hint, "Draft a new release" with Publish as the primary action.

### Harness

Wave 10's copy under a new identity: database `czui11` in the throwaway `czui-pg-w11` (port 5631), server on 18951,
cookie `cz_w11_token`, built with `make setup-tailwind download-mermaid download-htmx build-css build-backend build-cli`
(Tailwind v4.3.5) and a copy of that binary kept as the before build. Seed drift again: the demo repository is
`beatriz-fischer/brave-relay` (wave 10's `clever-orbit` branches, `long.txt`, the empty commit, plus `.github/
ISSUE_TEMPLATE` with `config.yml` and an eight-file commit), `amara-silva/quiet-beacon` the repository with merges,
`northwind-dev/rusty-harbor` the runs and logs, `beatriz-larsen/silent-beacon` the discussions; `siteadmin` forks
brave-relay and pushes `feature/fork-change` for cross-fork compare, is writer on four repositories, follows two users,
and closes brave-relay #2 as not planned; discussion 4 gets two threaded replies. `capture.js` takes `WIDTH` (1440, 820,
390) and a `nojs` flag for a JavaScript-disabled context; `pack.py` builds the reviewers' pair and narrow images. Six
captures ran in one call, one theme at a time per width. Container, servers and scratch data were removed
afterwards.

## Wave 12 re-score (2026-12-19)

Real app at origin/main `f5810dd4` (#420–#425) on a throwaway server seeded with `cz-admin seed --users 12 --orgs 2
--repos 10`, at 1440 × 900, 820 × 1180 and 390 × 844, light and dark. 232 states per width and theme (1,392 shots):
wave 11's 208, plus 24 for #420–#425 (the filtered notifications empty state, the review dialog after an empty submit,
tag rows and a pull request without JavaScript; the unresolved conversations entry and the Conflicts and unresolved
markers on repository and account lists; a commit in split view, with every file collapsed, a 520-line file collapsed
as a large diff and the sticky phone outline; the org People tab searched, empty and filtered to owners and its Invite
member dialog; the admin invite with an organization and Owner role, the created link and the invitations list; the
Files disclosure on tree and blob, the blob More actions menu, the board stage picker, the new pull request form and
wrapped pull request diffs). The screenshots are not kept in the repository; tickets cite state names from this capture.

Two independent reviewers, as in wave 11: Codex (GPT-6.3 Astra, high) over all 232 states in one run, and Claude (Opus
5.5, medium) in six shards of 37–39 states. Each saw a light/dark pair at 1440 and a four-panel strip (820 and 390, both
themes) per state, 464 images. Neither was told earlier scores. The Claude column is the mean of its six shards, and
each page area the mean of the shards that covered it. Both also gave a tablet and phone score, kept out of the overall
mean.

### Dimensions

Up 0.29 overall and 0.72 on tablet and phone: #424's phone layouts and wave 11's tickets 139–147 removed most of the
clipped strips and tables both reviewers named last wave. Feature completeness barely moves (+0.05): the Claude shards
mark down the empty Actions page, the blob's missing History and the new pull request title.

| Dimension | Wave 11 mean | Claude | Codex | Wave 12 mean | Δ wave 11 |
| --- | --- | --- | --- | --- | --- |
| Visual design | 8.15 | 8.42 | 8.75 | 8.58 | +0.43 |
| Information architecture | 7.97 | 8.21 | 8.50 | 8.35 | +0.38 |
| Interaction & feedback | 8.00 | 8.08 | 8.25 | 8.17 | +0.17 |
| Empty / error / edge | 8.00 | 7.96 | 8.50 | 8.23 | +0.23 |
| Accessibility | 7.65 | 7.96 | 8.25 | 8.10 | +0.45 |
| Content & microcopy | 8.12 | 8.25 | 8.50 | 8.38 | +0.26 |
| Dark mode | 8.47 | 8.75 | 9.00 | 8.88 | +0.40 |
| Feature completeness | 8.32 | 8.00 | 8.75 | 8.38 | +0.05 |
| **Overall** | **8.09** | **8.20** | **8.56** | **8.38** | **+0.29** |
| Tablet and phone layout (not in the mean) | 7.15 | 7.75 | 8.00 | 7.88 | +0.72 |

No dimension is at 9.5. Accessibility is still lowest (8.10, up 0.45), Dark mode highest (8.88; Codex 9.00).

### Pages

Discussions (-0.79) is a harness artefact, not a regression: the seed has no replies, and the four the harness inserted
by SQL had no author name and did not set the discussion's answer, so both reviewers saw "? replied" and "Answered 0".
Milestones (-0.24) moves on one shard's score of a state that still shows the Open tab.

| Page or area | Wave 11 | Claude | Codex | Wave 12 mean | Δ wave 11 | What moved it |
| --- | --- | --- | --- | --- | --- | --- |
| Dashboard (home, activity, attention) | 8.12 | 8.42 | 8.50 | 8.46 | +0.34 | Heatmap at natural size on phones (#424); repository table still clips language and update time at 390 |
| Notifications | 7.12 | 8.33 | 8.25 | 8.29 | +1.17 | Titles fit and filtered counts read N/M (#420); Saved gives no hint how a thread gets there |
| Profile, stars, my repositories | 7.92 | 8.17 | 8.50 | 8.33 | +0.41 | Heatmap strip (#424); Unstar is a bare star at 390 |
| Account settings | 8.25 | 8.25 | 8.75 | 8.50 | +0.25 | Two horizontal strips still end mid-label at 820 and 390 (157) |
| Repository home, tree, blob | 8.09 | 8.08 | 8.75 | 8.42 | +0.33 | Files disclosure and blob More actions land (#424); latest commit clipped at 390 (163) |
| Blame | 7.12 | 7.75 | 7.50 | 7.62 | +0.50 | Lowest area: author and date gone at 390 (155) |
| Commits and commit | 8.25 | 8.31 | 9.00 | 8.66 | +0.41 | Collapse, split and outline land (#422); large-diff note dropped at 390 (166) |
| Insights (pulse, contributors, dependencies) | 7.81 | 8.00 | 8.25 | 8.12 | +0.32 | Contributors drops line counts at 390 (163); Pulse captions clip at 820 |
| Branches and tags (refs) | 8.21 | 8.19 | 8.50 | 8.34 | +0.13 | History link and quiet Delete land (#420); no Compare action |
| File editors (new and edit file) | 8.12 | 7.92 | 8.75 | 8.33 | +0.21 | Toolbar fits at 390; upload page instructions sit in a placeholder |
| Issues (list, detail, new, edit) | 8.25 | 8.15 | 8.50 | 8.32 | +0.07 | Metadata now before the body on phones (#424), which both reviewers find pushes the form down (158); close reason not in words (159) |
| Milestones | 8.62 | 8.00 | 8.75 | 8.38 | -0.24 | Unchanged; one shard scored it on `repo-milestones-closed`, which still shows the Open tab (harness gap) |
| Pull request list and new pull request | 7.92 | 8.12 | 8.25 | 8.19 | +0.27 | Conflict and unresolved markers land (#421); new pull error placement (162), compare picker (160) |
| Pull request conversation and merge box | 8.18 | 8.44 | 8.75 | 8.59 | +0.41 | Unresolved conversations in the timeline and a neutral Ready header land (#421) |
| Pull request files and review | 8.06 | 8.19 | 8.50 | 8.34 | +0.28 | Wrapped diffs on phones (#424); review dialog shows two errors at once (153) |
| Actions (list, run, statuses) | 7.56 | 7.94 | 8.50 | 8.22 | +0.66 | Job graph and logs fit phones (#424); empty repository offers Run workflow (168), `ci/<job>` literal (169) |
| Discussions | 8.29 | 7.50 | 7.50 | 7.50 | -0.79 | Seed artefact: the harness added replies without an author name, so every reply reads "? replied" and the list says Answered 0; not scored against the app |
| Projects | 7.75 | 8.05 | 8.25 | 8.15 | +0.40 | Stage picker on phones (#424); Done column clipped at 820, card menu layering (170) |
| Wiki | 8.12 | 8.25 | 8.50 | 8.38 | +0.26 | Revision subject clipped at 390; search repeats title and slug |
| Releases | 8.34 | 8.17 | 8.75 | 8.46 | +0.12 | Draft beside an emphasised Publish; "1 tags" (164) |
| Gists | 8.25 | 8.25 | 8.50 | 8.38 | +0.12 | No-JavaScript Copy buttons that do nothing (165) |
| Organizations and teams | 7.75 | 8.12 | 8.25 | 8.19 | +0.44 | People search, roles and invite land (#423); avatar summary repeats the list (172) |
| Search, code search, palette, topic | 8.04 | 8.08 | 8.25 | 8.17 | +0.13 | Unknown type falls back silently (171); palette scope squeezes the prompt at 390 |
| Admin (settings, users, user, audit log, SSO, mode, runners, invite and create) | 8.00 | 8.00 | 8.25 | 8.12 | +0.12 | Org and role on invites land (#423); tables and audit log still clipped at 390 (154); invite copy (173) |
| Sign-in and recovery | 8.31 | 8.67 | 8.25 | 8.46 | +0.15 | Recovery copy still assumes mail the instance cannot send |
| Repository and organization settings | 8.06 | 8.19 | 8.75 | 8.47 | +0.41 | Rename rows very wide at 1440; strips at narrow widths (157) |
| New repository, import, fork | 8.62 | 8.50 | 9.00 | 8.75 | +0.13 | Consequences of mirror and README choices land after submit on phones |

### Findings

Named by both reviewers and opened as tickets 153–173 (`ready-for-agent`); none is fixed in this branch.

| # | Finding | States | Ticket |
| - | ------- | ------ | ------ |
| 1 | Review dialog shows the browser's "Please fill out this field" bubble over the inline rule | `w12-review-dialog-rejected` | 153 |
| 2 | Admin users and audit log tables still hide role, status, 2FA, action and target at 390 | `admin-users`, `audit-log`, `w12-admin-invitations` | 154 |
| 3 | Blame drops author and date at 390, leaving bare hashes | `blame` | 155 |
| 4 | Disabled-action hint squeezed into a narrow column beside the buttons at 390 | `new-organization`, `sso-settings` | 156 |
| 5 | Section strips cut the label before the current one mid-word, two strips stacked on settings | `account-settings`, `repo-settings`, `org-settings`, `admin-settings` at 820 and 390 | 157 |
| 6 | Issue and pull request metadata now fills the first phone screen before the title or body | `new-issue`, `issue`, `pull`, `w12-pull-new-metadata` at 820 and 390 | 158 |
| 7 | "Not planned" never appears in words on the list, header or timeline | `w11-issue-not-planned`, `w11-issues-closed-reason` | 159 |
| 8 | Compare picker shows a head branch while asking for one | `w11-compare-picker` | 160 |
| 9 | Closing a pull request is red, closing an issue is neutral; both reopen | `pull-close-dialog`, `issue-close-dialog` | 161 |
| 10 | Missing base marks the head select; a listing failure says "Fix the branches above" | `pull-new-missing-base`, `pull-new-listing-failed` | 162 |
| 11 | Repository home and contributors drop the commit subject and line counts at 390 | `repo`, `contributors` | 163 |
| 12 | "1 tags", "1 forks" | `repo`, `release` | 164 |
| 13 | Without JavaScript the Markdown toolbar, drop hint and Copy stay; sign-out is an unlabelled icon | `w11-nojs-*`, `w12-nojs-pull` | 165 |
| 14 | The large-diff note disappears at 390; added-only files show a red −0 | `w12-commit-large-diff`, `w11-commit-outline` | 166 |
| 15 | Split, Wrap lines and Expand all pressed states are faint grey shifts | `w12-commit-split`, `w12-pull-files-wrap`, `pull-files-expanders` | 167 |
| 16 | Actions with no workflows leads with Run workflow and five filters | `actions`, `actions-filters` | 168 |
| 17 | The run page shows the literal `ci/<job>`; the status command overflows at 390 with no Copy | `actions-run-statuses`, `actions-statuses` | 169 |
| 18 | Board's third column clipped at 820; the card menu sits under the next card's controls | `project-board`, `project-card-move-menu` | 170 |
| 19 | An unknown search type falls back to all results without saying so | `search-unknown-type` | 171 |
| 20 | Org People repeats every member as an avatar summary, even beside "No members match." | `org-people`, `w12-org-people-search-empty` | 172 |
| 21 | Admin invite: a placeholder org reads as a value, the link confirmation omits recipient, org and role | `w12-admin-invite-org-role`, `w12-admin-invite-link-created` | 173 |

### Tickets and branches

Tickets 153–173 in six branches by the code they touch. They can run in parallel, except that 157 changes the shared
tab strip components: a branch that edits a tab row rebases on it.

| Branch | Tickets | What |
| --- | --- | --- |
| `fix/wave-12-code-pages-on-phones` | 155, 157, 163, 164 | Blame attribution, section strips, repository home and contributors rows, count plurals |
| `fix/wave-12-issue-and-pull-forms` | 158, 159, 160, 161, 162 | Phone metadata summary, close reason in words, compare picker, close dialog weight, new pull errors |
| `fix/wave-12-diffs-and-review` | 153, 166, 167 | Review dialog validation, large-diff note on phones, diff toggle pressed state |
| `fix/wave-12-admin-and-orgs` | 154, 156, 172, 173 | Admin tables on phones, disabled-action hint, org People summary, admin invite copy |
| `fix/wave-12-actions-and-board` | 168, 169, 170 | Empty Actions page, run status context, board at 820 and card menu |
| `fix/wave-12-no-js-and-search` | 165, 171 | Controls hidden without JavaScript, unknown search type notice |

Named by one reviewer, for the next wave:

- The all-caps breadcrumb changes case-sensitive names (`A11Y-FIXTURE`, `V0.2`, a SHA as `136B1E2`) (two Claude
  shards).
- Long job names wrap a word per line in the run's job list instead of truncating (three Claude shards).
- Pulse captions clip at 820; the heatmap scale has no thresholds and its lowest step nears empty in dark (Codex).
- Notifications: Saved explains nothing about saving; filtered counts like 0/19 have no key at 390 (Codex).
- The open board Label menu does not show the active `label:bug` filter as checked (Claude).
- A pull request blocked by requested changes shows no merge button, disabled or bypass (Claude); the merge warning
  names one reviewer when two requested changes (Codex).
- The PR Files tab has no Review changes button in view at 390; the blob has no History or permalink (Claude).
- Conflict commands copy as one block with a manual edit and a literal `git add <files>` (Codex).
- Org Invite member: "Send invitation" while the help says access starts immediately (Codex).

### Feature gaps

1. **Blame at the parent revision** to step past a formatting commit (Codex).
2. **Compare from Branches**: ahead/behind links to a comparison, and a search on tags (Codex).
3. **Actions onboarding**: a path from an empty Actions page or a pull request's Checks to a first workflow (both).
4. **Code search** on other branches and exact phrases (Codex).
5. Smaller: a Review changes button on the Files tab at every width, a History action on the blob, the PR title from a
   single commit, source archives on releases (Claude).

### Not tickets

- Harness gaps: `bell-menu` (hover, not click), `w11-commits-filter-open` (no menu opens), `repo-milestones-closed`
  (Open tab), `repo-settings-selects`, `org-settings-selects`, `project-detail-board` and `project-detail-cards` equal
  their parents, as in wave 11. `new-file-upload` still equals `w11-upload-files`; `pull-files-review-menu` equals
  `review-dialog-open`.
- Seed artefacts: the authorless discussion replies and "Answered 0" (above); "Failed after 1m 00s" beside "Runner: Not
  assigned" and 0s steps (job times set by SQL with no runner); the 390 dark `w12-admin-invite-link-created` shot shows
  the 15-minute re-authentication lockout after six capture passes; "0h 00m" durations and comments all dated today.
- Kept from earlier lists: commit history's pager has no total; a failed run's red cross has no word; filters apply on
  change.

### Harness

Wave 11's copy under a new identity: database `czui12` in the throwaway `czui-pg-w12` (port 5641), server on 18971,
cookie `cz_w12_token`, built with `make setup-tailwind download-mermaid download-htmx build-css build-backend build-cli`
(Tailwind v4.3.5). Seed drift: `beatriz-fischer/brave-relay` pull requests 1 and 2 are closed now, so the review-thread
pull request is `amara-silva/quiet-beacon` #1 and the second `amara-silva/mellow-lantern` #1; the runs moved to
`siteadmin/solid-ledger` (run 2 the failed log, run 3 enriched with lint, deploy and a long-named job); the only
discussion is `amara-silva/mellow-lantern` #1 and has no replies, so four were inserted (one an answer, two threaded);
siteadmin needed writer rows on four repositories to close brave-relay #2 as not planned. `gitprep3.sh` adds a commit
with a 520-line file for the large-diff card. `capture.js` now loads the cached `playwright-core` with the cached
`chromium_headless_shell-1248`. Six captures ran one theme at a time per width (about five minutes each); five states
were re-shot after a selector or environment fix. Container, servers and scratch data were removed afterwards.

## Wave 13 re-score (2026-12-19)

Real app at origin/main `325751c4` (#427–#432, wave 12's tickets 153–173) on a throwaway server seeded with `cz-admin
seed --users 12 --orgs 2 --repos 10`, at 1440 × 900, 820 × 1180 and 390 × 844, light and dark. 235 states per width and
theme (1,410 shots): wave 12's 232 plus three for #432's phone metadata summary opened on an issue, a new issue and a
pull request. The screenshots are not kept in the repository; tickets cite state names from this capture.

Two independent reviewers, as in wave 12: Codex (GPT-6.3 Astra, high) over all 235 states in one run, and Claude (Opus
5.5, medium) in six shards of 35–40 states. Same images and method; neither was told earlier scores.

### Dimensions

Up 0.10 overall and 0.14 on tablet and phone. Interaction (+0.29) and Empty / error / edge (+0.35) move most: the
single review error, named close reasons, the unknown search type notice and the empty Actions page all landed.
Accessibility, Dark mode and Feature completeness hold within 0.05.

| Dimension | Wave 12 mean | Claude | Codex | Wave 13 mean | Δ wave 12 |
| --- | --- | --- | --- | --- | --- |
| Visual design | 8.58 | 8.46 | 8.75 | 8.60 | +0.02 |
| Information architecture | 8.35 | 8.29 | 8.50 | 8.40 | +0.05 |
| Interaction & feedback | 8.17 | 8.17 | 8.75 | 8.46 | +0.29 |
| Empty / error / edge | 8.23 | 8.17 | 9.00 | 8.58 | +0.35 |
| Accessibility | 8.10 | 7.88 | 8.25 | 8.06 | -0.04 |
| Content & microcopy | 8.38 | 8.25 | 8.75 | 8.50 | +0.12 |
| Dark mode | 8.88 | 8.71 | 9.00 | 8.85 | -0.03 |
| Feature completeness | 8.38 | 7.96 | 8.75 | 8.35 | -0.03 |
| **Overall** | **8.38** | **8.23** | **8.72** | **8.48** | **+0.10** |
| Tablet and phone layout (not in the mean) | 7.88 | 7.79 | 8.25 | 8.02 | +0.14 |

No dimension is at 9.5. Accessibility is still lowest (8.06), Dark mode highest (8.85). Codex is at 9.00 on Empty /
error / edge and Dark mode.

### Pages

Discussions (+1.04) recovers from wave 12's seed artefact: this seed has real reply authors and an accepted answer.
Milestones (-0.19) moves on the progress denominator and the same harness gap as before.

| Page or area | Wave 12 | Claude | Codex | Wave 13 mean | Δ wave 12 | What moved it |
| --- | --- | --- | --- | --- | --- | --- |
| Dashboard (home, activity, attention) | 8.46 | 8.33 | 8.75 | 8.54 | +0.08 | Heatmap shows only recent months at 390 with a faint fade |
| Notifications | 8.29 | 8.25 | 8.25 | 8.25 | -0.04 | Titles and event text still truncate together at 820 and 390 |
| Profile, stars, my repositories | 8.33 | 8.17 | 8.50 | 8.33 | +0.00 | Stargazer handles break at the hyphen (189); Following has no active tab |
| Account settings | 8.50 | 8.50 | 8.75 | 8.62 | +0.12 | One section picker on phones (#431) |
| Repository home, tree, blob | 8.42 | 8.06 | 8.75 | 8.41 | -0.01 | Files panel repeats the listing; no History for a path (feature) |
| Blame | 7.62 | 7.75 | 8.25 | 8.00 | +0.38 | Author, date and subject per run on phones (#431) |
| Commits and commit | 8.66 | 8.38 | 9.00 | 8.69 | +0.03 | PR commit titles cut to a few words at 390 (179); red keywords in added lines |
| Insights (pulse, contributors, dependencies) | 8.12 | 7.88 | 8.50 | 8.19 | +0.07 | Pulse captions clip at 820 and mixes 30-day, 5-week and all-time windows |
| Branches and tags (refs) | 8.34 | 8.12 | 8.50 | 8.31 | -0.03 | Tags carry no date or release link |
| File editors (new and edit file) | 8.33 | 8.08 | 8.75 | 8.42 | +0.09 | Direct commit to main preselected with a small replace warning |
| Issues (list, detail, new, edit) | 8.32 | 8.30 | 9.00 | 8.65 | +0.33 | Phone metadata summary and close reason in words (#432); comment footer wraps a word per line (182) |
| Milestones | 8.38 | 7.88 | 8.50 | 8.19 | -0.19 | Progress has no clear denominator; `repo-milestones-closed` still shows the Open tab (harness gap) |
| Pull request list and new pull request | 8.19 | 7.95 | 8.75 | 8.35 | +0.16 | Compare picker and form overflow at 390 (177); `is:ready` chip (185) |
| Pull request conversation and merge box | 8.59 | 8.50 | 9.00 | 8.75 | +0.16 | Merge box wraps "commits ahead" to six lines at 390 (187) |
| Pull request files and review | 8.34 | 8.38 | 8.50 | 8.44 | +0.10 | Paths lose the file name at 390 (179); single inline review error (#427) |
| Actions (list, run, statuses) | 8.22 | 8.00 | 8.50 | 8.25 | +0.03 | Empty page leads with Add a workflow (#430); log toolbar four rows at 390 (183) |
| Discussions | 7.50 | 8.33 | 8.75 | 8.54 | +1.04 | Recovers from wave 12's seed artefact: real authors and an answer in this seed |
| Projects | 8.15 | 8.20 | 8.50 | 8.35 | +0.20 | Board edge fade (#430); `#label:bug` missing from its menu (178); Delete on every phone row (184) |
| Wiki | 8.38 | 8.00 | 8.50 | 8.25 | -0.13 | Navigation drops below the article on phones; titles double as slugs |
| Releases | 8.46 | 8.00 | 8.75 | 8.38 | -0.09 | Draft shows "Released" in the About card; zero files beside a source archive |
| Gists | 8.38 | 8.33 | 8.50 | 8.42 | +0.04 | Script-only controls hidden without JavaScript (#429) |
| Organizations and teams | 8.19 | 8.19 | 8.75 | 8.47 | +0.28 | People summary on Overview only (#428); invite copy still says immediately (186) |
| Search, code search, palette, topic | 8.17 | 8.25 | 8.25 | 8.25 | +0.08 | Unknown type named (#429); palette scope squeezes the prompt (188) |
| Admin (settings, users, user, audit log, SSO, mode, runners, invite and create) | 8.12 | 8.05 | 8.50 | 8.28 | +0.16 | Rows stack on phones (#428); IP and Created off-screen at 820 (175); lockout leaves the button live (176) |
| Sign-in and recovery | 8.46 | 8.67 | 8.50 | 8.58 | +0.12 | Invalid-link pages still offer email the instance cannot send (180) |
| Repository and organization settings | 8.47 | 8.25 | 8.75 | 8.50 | +0.03 | Org and repository settings still use different form layouts |
| New repository, import, fork | 8.75 | 8.50 | 9.00 | 8.75 | +0.00 | Unchanged |

### Findings

Named by both reviewers and opened as tickets 174–190 (`ready-for-agent`); none is fixed in this branch.

| # | Finding | States | Ticket |
| - | ------- | ------ | ------ |
| 1 | Conflict commands copy as one block with a manual edit and `git add <files>`; Copy covers line 2 and lines clip at 390 | `pull-conflicts`, `pull-draft-conflicts` | 174 |
| 2 | Admin users and audit log lose Created, sign-in method and IP at 820 behind a fade | `admin-users`, `audit-log` | 175 |
| 3 | Re-authentication lockout says wait 15 minutes while the button stays live | `admin-mode-identity-error` | 176 |
| 4 | Compare picker and new pull request form overflow and truncate repository names at 390 | `w11-compare-*`, `pull-new-compare`, `pull-new-missing-base` | 177 |
| 5 | A board `#label:bug` filter is active but missing from the Label menu | `w11-board-filter-hash` | 178 |
| 6 | Pull request file paths lose the file name and commit titles cut to a few words at 390 | `pull-files`, `pull-commits-day-groups` | 179 |
| 7 | Invalid-link and reset pages still offer email the instance cannot send | `reset-password`, `finish-sign-up`, `verify-email` | 180 |
| 8 | Strips at 820 and 390 still open part-scrolled or end in fragments ("s 8", "ssigned 2") | `my-pulls`, `w12-my-pulls-markers`, `attention`, repository tabs | 181 |
| 9 | The comment footer hint wraps a word per line beside the buttons at 390 | `issue`, `w13-issue-metadata-open` | 182 |
| 10 | Log toolbar breaks into four rows at 390; the current match is not marked | `w11-log-viewer-search`, `actions-run-log` | 183 |
| 11 | Delete project takes most of each phone list row | `projects` | 184 |
| 12 | The `is:ready` chip reads as mergeable while it includes blocked pull requests | `w11-my-pulls-ready` | 185 |
| 13 | Org invite: "Send invitation" under copy that promises immediate access | `w12-org-invite-member-dialog` | 186 |
| 14 | Merge box wraps "commits ahead" to six lines beside Update branch at 390 | `pull`, `pull-behind` | 187 |
| 15 | Command palette: scope badge squeezes the prompt at 390; Recent shows other repositories under "this repository" | `command-palette` | 188 |
| 16 | Stargazer handles break at the hyphen at 390 | `stargazers`, `stars` | 189 |
| 17 | Issue and pull request list filters fill three rows before any result at 390 | `issues`, `pulls`, `my-pulls` | 190 |

Named by one reviewer, for the next wave:

- Completed issues and "closed" counts use the failure red (two Claude shards).
- Long job names wrap a word per line in the run's job list (three Claude shards).
- Syntax highlighting draws keywords red inside added lines (two Claude shards).
- The all-caps breadcrumb changes case-sensitive names (one Claude shard, again).
- Pulse captions clip at 820 and mix time windows (one Claude shard).
- Notification titles and event text truncate together at 820 and 390 (Codex).
- Milestone progress has no clear denominator (Codex); a draft release shows "Released" in the About card (Claude).
- The typed delete confirmation shows no mismatch message (Codex).

### Tickets and branches

Tickets 174–190 in four branches by the code they touch; they can run in parallel. 181 changes the shared strip
script and components, so a branch that edits a tab row rebases on it.

| Branch | Tickets | What |
| --- | --- | --- |
| `fix/wave-13-pull-requests` | 174, 177, 179, 185, 187 | Conflict commands, compare and new pull form on phones, file paths and commit titles, `is:ready` chip, merge box rows |
| `fix/wave-13-admin-and-auth` | 175, 176, 180, 186 | Admin tables at 820, lockout state, recovery copy, org invite copy |
| `fix/wave-13-lists-and-strips` | 181, 182, 189, 190 | Strip scrolling, comment footer, stargazer rows, list filters on phones |
| `fix/wave-13-boards-logs-palette` | 178, 183, 184, 188 | Board filter menu, log toolbar, project list rows, command palette |

### Feature gaps

1. **Path history** from the blob, blame and tree (both reviewers).
2. **Gist revisions** and a comparison (Codex).
3. **Code search** on other branches and exact phrases (Codex, again).
4. **Pending invitations** with revoke and resend in admin (Claude).

### Not tickets

- Harness gaps: `bell-menu`, `w11-commits-filter-open`, `w11-branch-picker-context` (no menu open),
  `repo-milestones-closed` (Open tab), `project-detail-cards` and `new-file-upload` equal their parents.
- Seed artefacts: "1m 00s" on cancelled jobs and "Failed after 1m 00s" with "Runner: Not assigned" (job times set by
  SQL); the 390 light `w12-admin-invite-link-created` shot again caught the re-authentication limit, which survives a
  server restart.

### Harness

Wave 12's copy under a new identity: database `czui13` in the throwaway `czui-pg-w13` (port 5651), server on 18991,
cookie `cz_w13_token`. The seed world changed again with the same `--seed`: runs in `northwind-dev/crisp-parser` (the
enrichment ids still fit), review threads in `sofia-haddad/rapid-harbor` #3, reviews on `zoe-okafor/swift-atlas` #5
(siteadmin authored #3, so it has no Review changes), merges and `lib/` in `swift-atlas`, discussions in `rapid-harbor`
#2 (answered) and #3 (threaded); brave-relay issue #4 is closed as not planned. `prep.sh` runs the whole setup from a
fresh seed, `seedfix.sql` adds the writer rows (`on conflict do nothing`: the seed already grants one), and each capture
pass starts its own server. Six passes ran one theme at a time per width; three states were re-shot at 1440 and 820
light after the review fixture moved. Container, servers and scratch data were removed afterwards.

## Wave 14 re-score (2026-12-19)

Real app at origin/main `6e11e609` (#434–#437, wave 13's tickets 174–190) on a throwaway server seeded with `cz-admin
seed --users 12 --orgs 2 --repos 10`, at 1440 × 900, 820 × 1180 and 390 × 844, light and dark. 245 states per width and
theme (1,470 shots): wave 13's 235 plus ten for what wave 13 changed: the phone Filters sheet on issues and on the
account pull requests, filter chips, a board Label menu with a value no card carries, the next log match, the project
row menu, a typed command palette, the org Add member dialog from the profile and from settings, and the locked identity
dialog. The screenshots are not kept in the repository; tickets cite state names from this capture.

Two independent reviewers, as in wave 13: Codex (GPT-6.3 Astra, high) over all 245 states in one run, and Claude (Opus
5.5, medium) in seven shards of 35 states. Same images and method; neither was told earlier scores.

### Dimensions

Down 0.13 overall; tablet and phone hold (+0.02). Most of the drop is in Interaction (-0.37), Content (-0.27) and Empty
/ error / edge (-0.24), and much of it traces to one harness artefact: this seed put the `pull` fixture in the same
repository as the enriched CI runs, so the pull request said "All checks have passed" above a failed run (see Not
tickets). Both reviewers made it their first finding. Feature completeness is the only dimension up (+0.10). With those
states re-shot on consistent data the overall is 8.41 (-0.07); see [Corrected scores](#corrected-scores).

| Dimension | Wave 13 mean | Claude | Codex | Wave 14 mean | Δ wave 13 |
| --- | --- | --- | --- | --- | --- |
| Visual design | 8.60 | 8.43 | 8.75 | 8.59 | -0.01 |
| Information architecture | 8.40 | 8.25 | 8.50 | 8.38 | -0.03 |
| Interaction & feedback | 8.46 | 8.18 | 8.00 | 8.09 | -0.37 |
| Empty / error / edge | 8.58 | 8.18 | 8.50 | 8.34 | -0.24 |
| Accessibility | 8.06 | 8.00 | 8.00 | 8.00 | -0.06 |
| Content & microcopy | 8.50 | 8.21 | 8.25 | 8.23 | -0.27 |
| Dark mode | 8.85 | 8.79 | 8.75 | 8.77 | -0.08 |
| Feature completeness | 8.35 | 8.14 | 8.75 | 8.45 | +0.10 |
| **Overall** | **8.48** | **8.27** | **8.44** | **8.35** | **-0.13** |
| Tablet and phone layout (not in the mean) | 8.02 | 8.07 | 8.00 | 8.04 | +0.02 |

No dimension is at 9.5. Accessibility is still lowest (8.00), Dark mode highest (8.77). The two reviewers are closer
than in wave 13 (0.17 apart, against 0.49).

### Pages

The pull request conversation (-0.78) carries the checks artefact; Codex scored it 7.75. Milestones (+0.27) and Admin
(+0.18) move most the other way.

| Page or area | Wave 13 | Claude | Codex | Wave 14 mean | Δ wave 13 | What moved it |
| --- | --- | --- | --- | --- | --- | --- |
| Dashboard (home, activity, attention) | 8.54 | 8.38 | 8.50 | 8.44 | -0.10 | Phone repositories table clips Language; 25 ungrouped feed pages |
| Notifications | 8.25 | 8.33 | 8.00 | 8.17 | -0.08 | "57 unread" over two saved rows; "0/57" without a legend (200) |
| Profile, stars, my repositories | 8.33 | 8.00 | 8.50 | 8.25 | -0.08 | Following has no active tab; Unstar is a lone star at 390 (204) |
| Account settings | 8.62 | 8.25 | 8.75 | 8.50 | -0.12 | Settings sub-navigation is a 15-item strip at 820 (198) |
| Repository home, tree, blob | 8.41 | 8.25 | 8.50 | 8.38 | -0.04 | Files tree repeats the listing on phones; Clone alone (205) |
| Blame | 8.00 | 7.75 | 8.25 | 8.00 | +0.00 | Unchanged; no prior-version blame (feature) |
| Commits and commit | 8.69 | 8.45 | 8.75 | 8.60 | -0.09 | "Copied" hides the hash (203); dangling separators at 390 (199) |
| Insights (pulse, contributors, dependencies) | 8.19 | 8.25 | 8.25 | 8.25 | +0.06 | Pulse captions still clip at 820; operator command shown to all (211) |
| Branches and tags (refs) | 8.31 | 8.31 | 8.50 | 8.41 | +0.10 | Tags still carry no date or release link (212) |
| File editors (new and edit file) | 8.42 | 8.00 | 8.75 | 8.38 | -0.04 | Direct commit to main preselected; upload state equals its parent |
| Issues (list, detail, new, edit) | 8.65 | 8.40 | 8.75 | 8.57 | -0.08 | Phone Filters sheet (#434) lands; values hidden in it (202); "#1" alone (206) |
| Milestones | 8.19 | 7.92 | 9.00 | 8.46 | +0.27 | A complete milestone still opens on "No open issues" (208) |
| Pull request list and new pull request | 8.35 | 8.25 | 8.50 | 8.38 | +0.03 | Compare form fits at 390 (#436); labels change with width (194) |
| Pull request conversation and merge box | 8.75 | 8.19 | 7.75 | 7.97 | -0.78 | Checks artefact; "3 of 5 jobs passed" counts skipped (191); conflict steps (193) |
| Pull request files and review | 8.44 | 8.30 | 8.50 | 8.40 | -0.04 | File names at 390 (#436); two gutters and expanders back to back (196, 197) |
| Actions (list, run, statuses) | 8.25 | 8.15 | 8.00 | 8.07 | -0.18 | Log toolbar two rows (#435) but icons unnamed (192); job names wrap (191) |
| Discussions | 8.54 | 7.92 | 8.50 | 8.21 | -0.33 | Answer stated four times; inline reply parent unclear (209) |
| Projects | 8.35 | 8.00 | 8.25 | 8.12 | -0.22 | Row menu holds only Delete; filtered phone board hides its match (210) |
| Wiki | 8.25 | 8.25 | 8.25 | 8.25 | +0.00 | History message "Add Ho…" at 390; raw Markdown in search (213) |
| Releases | 8.38 | 8.00 | 8.50 | 8.25 | -0.13 | "0 attached files"; a draft reads "Released" (214) |
| Gists | 8.42 | 8.31 | 8.50 | 8.41 | -0.01 | "Forks 0" looks disabled; asides repeat hints (215) |
| Organizations and teams | 8.47 | 8.31 | 8.75 | 8.53 | +0.06 | Add member copy agrees (#437); Leave sits in the Settings spot (218) |
| Search, code search, palette, topic | 8.25 | 8.30 | 8.25 | 8.28 | +0.03 | Palette prompt fits (#435); recents still contradict the scope (201) |
| Admin (settings, users, user, audit log, SSO, mode, runners, invite and create) | 8.28 | 8.42 | 8.50 | 8.46 | +0.18 | Tables fit at 820 and the lock disables Confirm (#437); typed delete silent (220) |
| Sign-in and recovery | 8.58 | 8.75 | 8.00 | 8.38 | -0.21 | Dead-link pages share one card (#437) but not which link; header links to itself (221) |
| Repository and organization settings | 8.50 | 8.25 | 8.75 | 8.50 | +0.00 | Rename inside the Save panel; two layouts (217) |
| New repository, import, fork | 8.75 | 8.50 | 9.00 | 8.75 | +0.00 | Unchanged |

### Findings

Named by both reviewers and opened as tickets 191–221 (`ready-for-agent`); none is fixed in this branch. Codex finding
numbers are from its single run; Claude's are per shard.

| # | Finding | States | Ticket |
| - | ------- | ------ | ------ |
| 1 | Long job names wrap a word per line; jobs listed twice; "3 of 5 jobs passed" counts skipped; "Re-run it to capture one" | `actions-run`, `actions-run-failed-job`, `pull-checks` | 191 |
| 2 | Log toolbar's Expand all, Collapse all and Timestamps are unnamed icons at 390 | `actions-run-log`, `w14-log-viewer-next-match` | 192 |
| 3 | Conflict commands clip and "Copied" covers the title at 390; conflicting file unmarked in Files; "not required to merge" | `pull-draft-conflicts`, `pull-conflicts-copied-viewport`, `pull-behind` | 193 |
| 4 | Compare picker labels change with width; head repository and "(missing)" truncate at 820 | `pull-new-compare*`, `w11-pull-new-cross-fork` | 194 |
| 5 | Drafts counted two ways; Checks filter with no row status and no "No checks" | `w12-*-pulls-markers`, `w11-repo-pulls-checks-menu` | 195 |
| 6 | Review dialog intro and blank Comment verdict; two expander rows for one gap | `review-dialog-open`, `pull-files-expanders` | 196 |
| 7 | Two gutters and a cut hunk header at 390; inline threads narrower than the diff | `pull-files`, `pull-unresolved-link-viewport` | 197 |
| 8 | Strip edges still cut words without a cue; settings sub-navigation is a long strip at 820 | `my-pulls`, `admin-users`, `settings-tokens` | 198 |
| 9 | Separators dangle at line ends; footer version breaks mid-token at 390 | `issues-list-dark-dividers`, `commit-add-only`, `login` | 199 |
| 10 | Notifications count the whole inbox in filtered views; "0/57" unexplained; mixed icons | `w11-notifications-saved`, `w12-notifications-filtered-empty` | 200 |
| 11 | Palette recents and the typed default still contradict the scope chip | `command-palette`, `w14-command-palette-typed` | 201 |
| 12 | Phone Filters sheet hides current values and covers chips; counts ignore the filter; sort as a chip | `w14-issues-filters-open`, `w14-issues-filtered-chips` | 202 |
| 13 | "Copied" replaces the commit hash | `repo-commits-copied-viewport` | 203 |
| 14 | Following has no active tab; heatmap clips; Unstar is a lone star; feed pages ungrouped | `w11-profile-followers`, `stars`, `activity-pager` | 204 |
| 15 | Files tree repeats the listing on phones; Clone alone; dashboard table clips Language | `w12-tree-files-open`, `repo`, `home` | 205 |
| 16 | "#1" alone on a line at 390; five wordings for empty metadata; title edit unmarked | `issue`, `w13-issue-metadata-open` | 206 |
| 17 | Template cards, the applied template and the chosen category look unselected | `w11-issue-template-*`, `new-discussion` | 207 |
| 18 | A complete open milestone opens on "No open issues" | `milestone`, `repo-milestones` | 208 |
| 19 | The answer is stated four times; the inline reply's parent is unclear | `discussion-answers`, `w11-discussion-reply-to` | 209 |
| 20 | Board column cut at 820; filtered phone board hides its match; row menu holds only Delete | `project-board`, `w11-board-filter-hash`, `w14-projects-row-menu` | 210 |
| 21 | Pulse captions clip at 820; "+50" unlabeled at 390; advisory command shown to every viewer | `pulse-zero-lines`, `contributors-zero-lines`, `dependencies` | 211 |
| 22 | Tags carry no date or release; phone tag rows; delete dialog does not name its effect | `w12-refs-tags`, `refs-delete-branch-dialog` | 212 |
| 23 | Wiki history cuts the message at 390; raw Markdown and repeated slugs in search | `w11-wiki-history`, `w11-wiki-search` | 213 |
| 24 | "0 attached files"; tag repeated three times; a draft featured as released | `w11-releases-index`, `release`, `w11-nojs-header` | 214 |
| 25 | "Forks 0" looks disabled; asides repeat hints; mixed chip styles | `gist`, `new-gist-footer` | 215 |
| 26 | Empty topic and stop-word searches give no next step | `topic`, `search-stop-words` | 216 |
| 27 | Rename inside the Save panel; repository and org settings use two layouts | `repo-settings`, `org-settings-selects` | 217 |
| 28 | Leave sits where Settings is; Add member cannot pick a team | `organizations`, `w14-org-add-member-dialog` | 218 |
| 29 | SSO fields half-width, uneven audit filters, users list drops fields at 390 | `sso-settings`, `audit-log`, `admin-users` | 219 |
| 30 | Typed delete shows no mismatch; free-text organization; two onboarding buttons | `admin-user-delete-typed`, `w12-admin-invite-org-role` | 220 |
| 31 | Auth header links to the current page; dead-link titles; locked dialog still asks for a password | `login`, `reset-password`, `w14-admin-mode-locked` | 221 |

Named by one reviewer, for the next wave:

- Completed issues and "closed" counts use the failure red (five Claude shards, again).
- The all-caps breadcrumb changes hashes and tags, and breadcrumbs come in four separator styles (four Claude shards).
- Danger-zone cards lose their red border in dark (three Claude shards).
- Syntax highlighting draws keywords red inside added lines (three Claude shards, again).
- Discussions has no New discussion button (two Claude shards).
- Close pull request wraps alone under the merge button at 390 (two Claude shards).
- Dark: dialogs have little edge definition (Claude); small red error text and the palette's active row are weak (Codex).
- "Ready for review" filter deselects every tab (Claude); direct commit to main is preselected (Codex, again).

### Tickets and branches

Tickets 191–221 in five branches by the code they touch; they can run in parallel. 198 edits the shared strip script and
settings navigation, and 199 the shared meta separators and footer, so a branch that edits a tab row or a meta line
rebases on `fix/wave-14-lists-and-navigation`.

| Branch | Tickets | What |
| --- | --- | --- |
| `fix/wave-14-actions-and-pull-requests` | 191–197 | Run page and log toolbar, conflict steps and merge box, compare labels, list counts, review dialog, files on phones |
| `fix/wave-14-lists-and-navigation` | 198–205 | Strips and settings navigation, separators, notifications, palette, Filters sheet, commits copy, profile, repository home |
| `fix/wave-14-issues-boards-discussions` | 206–210 | Issue header and metadata, templates, milestones, discussions, project boards |
| `fix/wave-14-repository-pages` | 211–216 | Insights, refs, wiki, releases, gists, empty searches |
| `fix/wave-14-settings-admin-auth` | 217–221 | Settings forms, organizations, admin on phones, typed delete and invites, auth copy and the locked dialog |

### Feature gaps

1. **Path history and prior-version blame** from the blob, blame and tree (Codex; both reviewers in wave 13).
2. **Discussion moderation**: edit, close, lock, pin and move category (two Claude shards).
3. **Code search** on other branches and exact phrases (Codex, again).
4. **Command palette actions** such as New issue (Claude), **audit log export** (Claude) and **keyboard card reordering**
   on boards (Claude).

### Not tickets

- Harness artefact: "All checks have passed" above a failed CI #3 on `pull` and `pull-checks`. The `pull` fixture is
  `northwind-dev/frosty-beacon` #1, in the same repository as the runs `enrich.sql` rewrites by SQL; the added lint,
  deploy and integration jobs write no commit statuses, so the banner (from commit statuses) and the run (from jobs)
  disagree. Both reviewers' first finding; it pulls the pull request conversation and Interaction down. Wave 15 should
  enrich a run in a repository with no listed pull request. The "3 of 5 jobs passed" count beside it is real (191).
- Seed artefacts: "1m 00s" on cancelled jobs and "Runner: Not assigned" after a failure (job times set by SQL);
  `admin-users` showing a pending invitation in dark only (the light pass's `w12-admin-invite-link-created` made it);
  the invite link on 127.0.0.1 (the throwaway server's base URL).
- Harness gaps: `bell-menu`, `w11-commits-filter-open` (no menu open), `repo-milestones-closed` (Open tab) and
  `new-file-upload` equal their parents.

### Harness

Wave 13's copy under a new identity: database `czui14` in the throwaway `czui-pg-w14` (port 5681), server on 19011,
cookie `cz_w14_token`. The seed world changed again with the same seed (2 discussions and 5 runs, against 4 and 4):
runs in `northwind-dev/frosty-beacon` (the enrichment ids still fit), review threads in `beatriz-larsen/hollow-relay` #1,
reviews on `beatriz-fischer/brave-relay` #1 (set to ready by SQL: a draft has no Review changes), merges and `lib/` in
`northwind-dev/clever-vault`. The seed has no answered or threaded discussion, so `seedfix.sql` adds replies to
`hollow-relay` discussion 1 (threaded, reply 6 for `reply_to`) and an accepted answer to `frosty-beacon` discussion 1. The
re-authentication lockout lives in the database, so each pass clears `reauth_failures` first and
`w14-admin-mode-locked` runs last. Six passes ran one theme at a time per width; six menu states were re-shot at 390
after opening the phone Filters sheet first (#434 moved the menus into it). Container, servers and scratch data were
removed afterwards.

### Corrected scores

After the PR, `pull`, `pull-commits`, `pull-files` and `pull-checks` were re-shot at all three widths in both themes on
a pull request whose checks agree: `ines-novak/frosty-widget` #1 on a fresh seed, its changes-requested review removed,
siteadmin given write access and its head commit two passing statuses, with no run in that repository. The same two
reviewers that saw them (the Codex run and Claude shard 2) viewed the corrected shots and revised their scores for the
whole review. Codex withdrew its findings 1 and 2, narrowed 9 and 19, and added two small phone findings (the
`pull-checks` summary wraps into three columns at 390; a hunk range cuts beside "15 hidden lines" in `pull-files`);
Claude shard 2 withdrew its findings 1 and 2. The "3 of 5 jobs passed" count is still real: the corrected fixture has no
run, and `internal/handler/pull_checks_runs.go` counts skipped jobs as passed, so ticket 191 stands.

| Dimension | Wave 13 mean | Claude | Codex | Corrected mean | Δ wave 13 | First pass |
| --- | --- | --- | --- | --- | --- | --- |
| Visual design | 8.60 | 8.43 | 8.75 | 8.59 | -0.01 | 8.59 |
| Information architecture | 8.40 | 8.25 | 8.50 | 8.38 | -0.03 | 8.38 |
| Interaction & feedback | 8.46 | 8.21 | 8.50 | 8.36 | -0.10 | 8.09 |
| Empty / error / edge | 8.58 | 8.21 | 8.50 | 8.36 | -0.22 | 8.34 |
| Accessibility | 8.06 | 8.00 | 8.00 | 8.00 | -0.06 | 8.00 |
| Content & microcopy | 8.50 | 8.25 | 8.50 | 8.38 | -0.12 | 8.23 |
| Dark mode | 8.85 | 8.79 | 8.75 | 8.77 | -0.08 | 8.77 |
| Feature completeness | 8.35 | 8.14 | 8.75 | 8.45 | +0.10 | 8.45 |
| **Overall** | **8.48** | **8.29** | **8.53** | **8.41** | **-0.07** | **8.35** |
| Tablet and phone layout (not in the mean) | 8.02 | 8.07 | 8.00 | 8.04 | +0.02 | 8.04 |

| Page or area | Wave 13 | Claude | Codex | Corrected mean | Δ wave 13 | First pass |
| --- | --- | --- | --- | --- | --- | --- |
| Pull request conversation and merge box | 8.75 | 8.31 | 8.75 | 8.53 | -0.22 | 7.97 |
| Pull request files and review | 8.44 | 8.35 | 8.50 | 8.43 | -0.01 | 8.40 |
| Actions (list, run, statuses) | 8.25 | 8.15 | 8.25 | 8.20 | -0.05 | 8.07 |

Every other page row is unchanged. The remaining -0.07 is within a single Codex run's swing; the one real dip is Empty /
error / edge (-0.22), from findings in the states added for wave 13's changes (the Filters sheet hides its values, the
log toolbar's icons have no names).

`cz-admin seed` with the same seed on the same binary built a different world an hour apart (brave-relay #1 closed, the
runs in `siteadmin/rapid-kiln`, one discussion), so waves are not scored on identical data either. For wave 15, keep CI
enrichment out of the `pull` fixture's repository and check the seed world before remapping.

## Wave 15 re-score (2026-12-22)

Real app at origin/main `0c6768c3547b35d3129a8f1b05a33801b29ee2f1` (#439, #441–#444, wave 14's tickets 191–221) on a
throwaway server seeded with `cz-admin seed --users 12 --orgs 2 --repos 10`, at 1440 × 900, 820 × 1180 and 390 × 844,
light and dark. 274 states per width and theme (1,644 shots): wave 14's 245 plus 29 for what wave 14 changed. #445
landed during the wave and only changes a test helper. The screenshots are not kept in the repository; tickets cite
state names from this capture.

Two independent reviewers, as in wave 14: Codex (GPT-6.3 Astra, high) over all 274 states in one run, and Claude (Opus
5.5, medium) in eight shards of 35 states (29 in the last). Same images, and wave 14's brief with two notes added (native
username suggestions, invented job times); neither was told earlier scores.

### Dimensions

Every delta is against wave 14's **corrected** scores (overall 8.41), not its first pass (8.35). Up 0.22 overall; tablet
and phone up 0.34. Claude moves from 8.29 to 8.41 and Codex from 8.53 to 8.84, so more than half of the gain is one
Codex run, whose swing between waves has been large before. Both reviewers are up, and no dimension falls. No dimension
reaches 9.5: Dark mode is closest (8.89) and Accessibility lowest (8.16).

| Dimension | Wave 14 mean | Claude | Codex | Wave 15 mean | Δ wave 14 |
| --- | --- | --- | --- | --- | --- |
| Visual design | 8.59 | 8.59 | 9.00 | 8.80 | +0.21 |
| Information architecture | 8.38 | 8.34 | 8.75 | 8.55 | +0.17 |
| Interaction & feedback | 8.36 | 8.34 | 9.00 | 8.67 | +0.31 |
| Empty / error / edge | 8.36 | 8.47 | 9.00 | 8.73 | +0.37 |
| Accessibility | 8.00 | 8.06 | 8.25 | 8.16 | +0.16 |
| Content & microcopy | 8.38 | 8.47 | 8.75 | 8.61 | +0.23 |
| Dark mode | 8.77 | 8.78 | 9.00 | 8.89 | +0.12 |
| Feature completeness | 8.45 | 8.25 | 9.00 | 8.62 | +0.18 |
| **Overall** | **8.41** | **8.41** | **8.84** | **8.63** | **+0.22** |
| Tablet and phone layout (not in the mean) | 8.04 | 8.25 | 8.50 | 8.38 | +0.34 |

### Pages

The baseline is wave 14's page table, with its three corrected rows (pull request conversation 8.53, pull request files
8.43, Actions 8.20). Discussions and File editors (+0.45) move most; Gists (-0.06) is the only page down. What moved it
names the main cause seen in the reviews; it is not measured, and "settled" means the earlier finding was not raised
again.

| Page or area | Wave 14 | Claude | Codex | Wave 15 mean | Δ wave 14 | What moved it |
| --- | --- | --- | --- | --- | --- | --- |
| Dashboard (home, activity, attention) | 8.44 | 8.67 | 8.75 | 8.71 | +0.27 | Feed still ungrouped; heatmap has no number scale |
| Notifications | 8.17 | 8.31 | 8.25 | 8.28 | +0.11 | Mentions name no thread (230); phone rows cut (231) |
| Profile, stars, my repositories | 8.25 | 8.50 | 8.75 | 8.62 | +0.38 | Follow and tabs settled (204); summaries sink at 820 (242) |
| Account settings | 8.50 | 8.62 | 9.00 | 8.81 | +0.31 | Section picker at 820 (198) holds |
| Repository home, tree, blob | 8.38 | 8.31 | 8.50 | 8.41 | +0.03 | Phone file list settled (205); no path history (feature) |
| Blame | 8.00 | 8.25 | 8.25 | 8.25 | +0.25 | No commit subject at 1440 (243) |
| Commits and commit | 8.60 | 8.45 | 8.75 | 8.60 | +0.00 | UTC filter over local times (234); Copied covers the author (224) |
| Insights (pulse, contributors, dependencies) | 8.25 | 8.25 | 8.75 | 8.50 | +0.25 | Pulse periods and sparkline scales (244) |
| Branches and tags (refs) | 8.41 | 8.60 | 8.50 | 8.55 | +0.14 | Tag dates and releases landed (212); ages cut at 390 (245) |
| File editors (new and edit file) | 8.38 | 8.67 | 9.00 | 8.83 | +0.45 | Upload state now shows files; replacements unmarked (246) |
| Issues (list, detail, new, edit) | 8.57 | 8.54 | 9.00 | 8.77 | +0.20 | Header and metadata settled (206); toolbar and summary cut at 390 (235, 236) |
| Milestones | 8.46 | 8.62 | 9.00 | 8.81 | +0.35 | Ready-to-close state landed (208); closed cards dim (240) |
| Pull request list and new pull request | 8.38 | 8.19 | 8.75 | 8.47 | +0.09 | Dead-end head branch (225); filter leaves no tab selected (232) |
| Pull request conversation and merge box | 8.53 | 8.45 | 9.00 | 8.72 | +0.20 | Consistent checks fixture; "optional" above a conflict (223) |
| Pull request files and review | 8.43 | 8.46 | 9.00 | 8.73 | +0.30 | Single gutter and expanders landed (196, 197); wrapped code (227) |
| Actions (list, run, statuses) | 8.20 | 8.42 | 8.75 | 8.58 | +0.38 | Job counts and log menu landed (191, 192); times hidden at 390 (222) |
| Discussions | 8.21 | 8.31 | 9.00 | 8.66 | +0.45 | Answer stated once (209); replacing an answer unexplained (241) |
| Projects | 8.12 | 8.20 | 8.50 | 8.35 | +0.23 | Row menu overlap (237); cue covers Done at 820 (238) |
| Wiki | 8.25 | 8.33 | 8.75 | 8.54 | +0.29 | History and search settled (213); title rule contradicts itself (247) |
| Releases | 8.25 | 8.31 | 9.00 | 8.66 | +0.41 | Draft and file counts settled (214); Publish changes colour (248) |
| Gists | 8.41 | 8.20 | 8.50 | 8.35 | -0.06 | Rows show no file name; another owner under viewer tabs (249) |
| Organizations and teams | 8.53 | 8.35 | 8.75 | 8.55 | +0.02 | Leave and Add member settled (218); personal account in the list (256) |
| Search, code search, palette, topic | 8.28 | 8.29 | 8.75 | 8.52 | +0.24 | Empty searches settled (216); "counted on open" (250) |
| Admin (settings, users, user, audit log, SSO, mode, runners, invite and create) | 8.46 | 8.32 | 8.75 | 8.54 | +0.08 | Typed delete and picker landed (220); role without organization (251) |
| Sign-in and recovery | 8.38 | 8.88 | 8.75 | 8.81 | +0.43 | Header links and dead-link titles landed (221); contact differs (252) |
| Repository and organization settings | 8.50 | 8.54 | 9.00 | 8.77 | +0.27 | Rename has its own section (217); no old and new path (255) |
| New repository, import, fork | 8.75 | 8.75 | 9.00 | 8.88 | +0.12 | Little changed |

### Findings

Opened as tickets 222–257 (`ready-for-agent`); none is fixed in this branch. Both reviewers named 34 of them. Two rest
on one reviewer and were opened because the code confirms a defect: 229 (Claude) and 237 (Codex). Codex finding numbers
are from its single run; Claude's are per shard. The tickets name the code where a cause was traced; the rest were
checked against the shots or rest on both reviewers seeing the same thing.

| # | Finding | States | Ticket |
| - | ------- | ------ | ------ |
| 1 | Run age, run duration and job durations are hidden at 390; the job icon sits alone above the name | `actions`, `actions-filters`, `actions-run` | 222 |
| 2 | Merge box calls the update optional above a conflict and has no row for non-required checks; the title tick reads as approval | `pull-conflicts`, `pull-draft-conflicts`, `w15-pull-with-run` | 223 |
| 3 | A failed copy selects nothing; the Copied pill covers the author at 390 | `pull-conflicts-copied-viewport`, `repo-commits-copied-viewport` | 224 |
| 4 | New pull request preselects a branch with nothing to merge; repository names cut at 390; introduction ignores empty and failed states | `new-pull`, `pull-new-compare*`, `pull-new-missing-base` | 225 |
| 5 | Unresolved threads offer Resolve beside cut text; the linked thread loses its file name; headers wrap in two columns | `pull`, `pull-unresolved-threads*`, `pull-unresolved-link-viewport` | 226 |
| 6 | Wrapped code restarts under the sign and splits tokens at 390 | `commit`, `pull-unresolved-link-viewport`, `w15-pull-thread-reply-open` | 227 |
| 7 | A cancelled job says to re-run it, but the button names failed jobs only | `w15-actions-run-cancelled-job` | 228 |
| 8 | "Closes #2" is plain text although the editor says `#` links issues (one reviewer, confirmed in the code) | `pull-unresolved-threads-2`, `new-issue` | 229 |
| 9 | Mentions carry no thread title or number | `w15-notification-folders-filtered` | 230 |
| 10 | At 390 the header button wraps, titles are cut, filtered counts push Saved away and the settings link is missing | `notifications`, `w11-notifications-saved`, `w11-notifications-search` | 231 |
| 11 | A status filter leaves no tab selected; three tab rows stack at 390 | `w11-my-pulls-ready`, `w11-my-pulls-ci-failing`, `my-pulls` | 232 |
| 12 | Filter panels blend into the list in dark and have no Done control | `issues-label-menu`, `pulls-label-menu`, `w14-issues-filters-open` | 233 |
| 13 | Date filter is in UTC over local times; active commit filters are unmarked | `w11-commits-filter-open`, `w11-commits-filtered`, `w11-commits-merges-only` | 234 |
| 14 | The metadata summary is cut at 390; the lock sits alone above the title | `issue`, `issue-closed`, `new-issue` | 235 |
| 15 | Editor tools past the link button are cut at 390 with no cue | `issue`, `discussion`, `new-issue` | 236 |
| 16 | The next row's "…" is drawn over the open project menu, beside Delete (one reviewer, confirmed in the code) | `w14-projects-row-menu` | 237 |
| 17 | "More columns" covers the Done header at 820; an open menu hides the phone stage strip | `project-board`, `project-detail-board`, `w12-board-stage-picker` | 238 |
| 18 | Close is the only board action; card edits show no save status; no in-column reorder without dragging | `project-detail-board`, `project-detail-cards`, `project-card-move-menu` | 239 |
| 19 | Closed milestones dim their open count; counts wrap from labels at 390 | `repo-milestones-closed`, `repo-milestones`, `milestones` | 240 |
| 20 | "Mark as answer" hides that it replaces one; switching a template does not say what happens to edits | `discussion-answers`, `w15-discussion-reply-composer`, `w11-issue-template-form` | 241 |
| 21 | Repository and profile summaries sink under long content at 820; the last author is cut at 390 | `repo`, `profile`, `w11-profile-follow` | 242 |
| 22 | Blame omits the subject at 1440 and explains a bar phones do not draw | `blame` | 243 |
| 23 | Pulse mixes periods; contributor sparklines each have their own scale | `pulse`, `pulse-zero-lines`, `contributors` | 244 |
| 24 | Ref rows cut the age at 390; the delete dialog does not name the pull request; tags have no search or jump | `refs`, `w11-refs-branch-context`, `w12-refs-tags` | 245 |
| 25 | Uploads do not mark the files they replace; the heading names a target before it is chosen | `new-file-upload`, `w11-upload-files`, `new-file` | 246 |
| 26 | The wiki title rule contradicts itself; the page list and Search are out of reach on phones | `new-wiki-page`, `edit-wiki-page`, `new-wiki-page-footer` | 247 |
| 27 | Publish changes colour between pages; "−0" shows in red | `new-release`, `w11-releases-index`, `w15-release-draft-detail` | 248 |
| 28 | Gist rows show no file name; Delete wraps alone at 390; another owner's gist sits under the viewer's tabs | `gists`, `gist`, `w11-nojs-gist` | 249 |
| 29 | "Counted on open" on an open tab; faint selection in the palette, branch picker and file tree | `w15-code-search-empty`, `code-search`, `search` | 250 |
| 30 | Role stays on with no organization; create user omits the username rules; role help ignores teams | `w11-admin-invite-dialog`, `w12-admin-invite-org-role`, `w11-admin-create-dialog` | 251 |
| 31 | "Confirming is locked" is vague; dead-link pages do not name the administrator forgot-password names | `w14-admin-mode-locked`, `admin-mode-identity-error`, `forgot-password` | 252 |
| 32 | The 404 page repeats itself and offers no search | `not-found` | 253 |
| 33 | The audit log drops the IP address and sorting at 390 | `audit-log`, `w15-audit-filters-open` | 254 |
| 34 | Rename never shows the old and new paths together | `w15-repo-rename`, `w15-repo-rename-dialog`, `w15-org-rename` | 255 |
| 35 | Personal account in the organizations list; people shown as initials with no visible names | `organizations`, `w15-org-row-menu`, `profile` | 256 |
| 36 | LDAP syntax examples are placeholders that vanish while typing | `sso-settings` | 257 |

Named by one reviewer, for the next wave:

- Completed issues and "closed" counts use the failure red (five Claude shards, third wave running; Codex has not named
  it).
- The all-caps breadcrumb changes hashes and repository names, and separators differ between pages (five Claude shards,
  again).
- Reopen issue is a filled green button beside a filled Comment (two Claude shards).
- The Files changed tab of your own pull request has no review button (two Claude shards).
- Commit is plain text on a release page (two Claude shards).
- Dialogs differ: close button, footer divider and confirm colour (three Claude shards).
- Actions filters need an Apply click, unlike the other lists (one Claude shard).
- The admin area has no title and the header shows the personal account (four Claude shards).
- The Review dialog does not name the pull request title or repository; "Accept both" does not state the order (Codex).
- Your own reaction is shown by its border only (three Claude shards).

From wave 14's one-reviewer list, the Ready for review filter is now named by both (232). The missing New discussion
button was not repeated. Red closed counts and capital breadcrumbs were, by Claude again.

### Tickets and branches

Tickets 222–257 in five branches by the code they touch; they can run in parallel. Files more than one branch edits:

- `project_detail.templ`: 238 and 239 (projects branch) and the card avatars of 256 (settings branch).
- Pull request list rows: 232 (lists branch) and the reviewer avatar of 256.
- `copy_button.templ` and the commit rows: 224 (pull requests branch) and the filter bar of 234 (lists branch).
- Notification and issue code: 230 and 235 (lists branch) and the body rendering of 229 (pull requests branch).
- Profile page: 242 (repository branch) and the organization avatars of 256. Whoever lands second rebases; 256 is best
  done last.

| Branch | Tickets | What |
| --- | --- | --- |
| `fix/wave-15-pull-requests-and-actions` | 222–229 | Runs on phones, merge box, copy fallback, new pull request, review threads, wrapped code, re-run label, `#N` links |
| `fix/wave-15-lists-and-notifications` | 230–236 | Mentions, notifications, account lists, filter panels, commit filters, phone metadata, editor toolbar |
| `fix/wave-15-projects-milestones-discussions` | 237–241 | Project menus, boards, card dialog, milestones, answers and templates |
| `fix/wave-15-repository-pages` | 242–250 | Repository and profile summaries, blame, insights, refs, uploads, wiki, releases, gists, search and pickers |
| `fix/wave-15-settings-admin-auth` | 251–257 | Invites, locked and dead-link copy, 404, audit log, rename, organizations and initials, SSO |

### Feature gaps

1. **Path history** from the blob and tree, and prior-version blame (both reviewers, again).
2. **Closing as a duplicate** with a link to the original, and a comment on close (Claude).
3. **Generated release notes**, tar.gz archives and tag comparison (Claude).
4. **Branch rows** with their pull request and its state (two Claude shards).
5. **New pull request** with assignee and milestone, and "allow edits from maintainers" for forks (Claude).
6. **Audit log export** (Claude, again), **priority filter** for issues (Claude), **gist revisions** (Codex).

### Not tickets

- Not real: the advisory command shown to every visitor (`dependencies.templ` shows it to site admins, and the capture
  is signed in as one); the phone log menu's Timestamps without a state (it has a check when on); the phone board with
  one reachable column (the stage picker reaches the others); no blank issue (it exists and the fixture repository turns
  it off).
- Deliberate: a search marks the whole word its prefix matched (`highlight.go`); the README renders on the repository
  home, not on `/tree`.
- Harness: `bell-menu` shows a focused bell and no menu, because the bell is a link; the copy failure in
  `pull-conflicts-copied-viewport` comes from the headless browser refusing the clipboard, though what the page then
  does is real (224).
- Seed: job times and runners set by SQL; the invite link on 127.0.0.1. All 63 seeded mentions lack a title, and so do
  real ones (230).

### Harness

Wave 14's copy under a new identity: database `czui15` in the throwaway `czui-pg-w15` (port 5711), server on 19031,
cookie `cz_w15_token`. The served `main.css` matched the fresh build. Wave 14's artefact did not return: the enriched
run sits in `siteadmin/a11y-fixture`, which has no pull request, and its commit statuses were checked against its jobs.
The `pull` fixture is `northwind-dev/quiet-ledger` #4, with two passing external statuses and no run;
`northwind-dev/plain-pipeline` #2 covers a pull request with a real seeded run.

Four of wave 14's gaps are closed: `new-file-upload`, `repo-milestones-closed`, `w11-commits-filter-open` and
`w11-branch-picker-context` now show their own state. Settings pages reopen the last section (sessionStorage) and the
diff view sticks (localStorage), so both are cleared before each state. Five states failed on the first run for changed
labels and selectors and were re-shot in all six passes.

Still equal or near-equal: `actions-run`, `actions-run-failed-job` and `actions-run-statuses` (the failed job opens by
default); three phone-only states at 1440 and 820 (`w15-pull-files-phone-outline`, `w15-pull-files-view-menu`,
`w15-log-view-menu`); `w11-notifications-search`, still an empty result in this seed. The seed world differs from wave
14's, so the two waves are not scored on identical data. Container, server and database were removed afterwards.
