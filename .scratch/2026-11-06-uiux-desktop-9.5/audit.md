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
