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
