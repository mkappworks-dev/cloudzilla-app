# Next steps after the desktop 9.5 programme

Created: 2026-12-11
Category: enhancement
Status: done

Research only: no app code changed. Checked at `be98f5c3` (#357 merged). Every finding below was confirmed in code or
docs unless marked **unverified**. Each has a ticket under [issues/](./issues/), all `needs-triage` so the maintainer
picks what to do.

## Problem Statement

Every spec in `.scratch/` is `done` except the desktop 9.5 programme, and the last waves of that programme landed in
#354–#357. What remains to do is scattered: "Out of scope" notes in two dozen specs, "Not implemented" sections in the
docs, features a GitHub or Forgejo user would expect, and engineering gaps no ticket has named. This spec gathers the
ones worth acting on, ranks them and groups them into work streams.

## Still open in the tracker

- **Ticket 22, wave 4 re-score** (`.scratch/2026-11-06-uiux-desktop-9.5/issues/22-polish-loop.md`, `ready-for-agent`).
  Waves 1–3 shipped. Wave 3 averaged 8.20, with Accessibility lowest at 7.75, so the "≥ 9.5" box is unticked. Run the
  wave 4 re-score at current `main` with the same harness and both reviewers. Ticket 47's two deliberate trade-offs
  (Author menu lists only the current page's authors; an out-of-range page shows the last page with a notice) are for
  those reviewers to judge. Consider scoring 390 and 820 widths too: ticket 52 checked overflow only, and tickets 19,
  20 and 26 below come from what it missed.
- **Ticket 47** shipped in #357 and is `done`.
- **Tracker hygiene:** the ops spec (`2026-10-06-ops-health-metrics-backup`) has unticked top-level boxes although its
  tickets are done and the `HEALTHCHECK` exists (`Dockerfile:50`). Dev-hot-reload ticket 02 is `done` with two
  unverified boxes. No ticket: tick or annotate them when next in those files.
- `grep -rn TODO internal cmd` finds only `context.TODO()` in one test. No code TODOs.

## Ranked findings

Type: **bug** (wrong today), **gap** (missing feature), **QoL** (works, but costs the user). Effort: S ≤ 1 day, M a few
days, L a week or more.

| #   | Finding                                                                                  | Type | Effort | Evidence                                                                         | User impact                                                                |
| --- | ---------------------------------------------------------------------------------------- | ---- | ------ | -------------------------------------------------------------------------------- | -------------------------------------------------------------------------- |
| 01  | Known or short JWT secret only warns; compose ships one                                  | bug  | S      | `cmd/server/main.go:41`, `docker-compose.yml:31`                                 | A default compose install lets anyone sign a superadmin session            |
| 02  | Git smart-HTTP and archive downloads die at the 15 s server deadlines                    | bug  | S      | `cmd/server/main.go:184-185`; no deadline lift in `git_http.go`                  | Large HTTP clones and pushes fail; zip downloads arrive truncated          |
| 03  | Approvals still count after new commits are pushed                                       | bug  | M      | `internal/store/pull_review_store.go:227`                                        | Required reviews can be bypassed by pushing after approval                 |
| 04  | No global security headers; `cookie_secure` ignores an https `base_url`                  | gap  | S      | `router.go:65-98`, `config.go:418`                                               | Clickjacking on settings pages; cookies without `Secure` on HTTPS          |
| 05  | Git smart-HTTP accepts the session cookie; CSRF exemption is a path-suffix match         | gap  | S      | `router.go:845-855`, `csrf.go:148-154`                                           | Defence in depth against same-site pushes and file commits                 |
| 06  | Password login throttled per IP only                                                     | gap  | M      | `router.go:33-35`                                                                | Credential stuffing has no per-account ceiling                             |
| 07  | Container runs as root                                                                   | gap  | M      | `Dockerfile` has no `USER`                                                       | Any parsing bug runs as root over `/data`                                  |
| 08  | Untyped pending-2FA token; git errors sent to clients                                    | gap  | S      | `totp_service.go:227-241`, `git_http.go:354`                                     | Fragile session boundary; internal error text leaks                        |
| 09  | Migrations take no lock and record outside the migration; no migrate-on-start            | gap  | S-M    | `internal/db/migrate.go:21-80`                                                   | Concurrent or interrupted upgrades break; every upgrade is manual          |
| 10  | Trash purge never runs on daily restarts; digest duplicates per instance; no worker wait | bug  | S      | `cmd/server/main.go:162-178,248-283`                                             | Deleted repos never reclaimed; N digests; silent SMTP failures             |
| 11  | No retention for webhook deliveries and notifications                                    | gap  | M      | no `DELETE FROM` in `internal/store/` for either                                 | Tables and backups grow forever                                            |
| 12  | CI: no `-race`, no `dev` tag build, no backup round trip                                 | gap  | S      | `ci.yml:115,185`; `docs/testing.md:11-24`                                        | Races and `make dev` breaks ship green; backup path never exercised        |
| 13  | Search swallows errors and caps at 20 per type                                           | bug  | S-M    | `search_service.go:16,52-100`; `search_page_handler.go:27`                       | A DB error looks like "no results"; result 21+ unreachable                 |
| 14  | Review requests and assignments send no notification                                     | gap  | S-M    | `model/notification.go:8-21`; `pull_review_service.go:185`                       | Reviewers never learn they were asked; inbox filter looks broken           |
| 15  | Failed CI Runs and failing mirrors notify no one                                         | gap  | S-M    | `workflow_run_service.go:56`; `docs/repo-mirrors.md:63`                          | Broken `main` and stale mirrors go unnoticed for days                      |
| 16  | Notification email has no unsubscribe, footer or threading                               | gap  | S      | `email_service.go:40,126-180`                                                    | Deliverability risk; one unthreaded mail per event                         |
| 17  | Saved replies can be created but never inserted                                          | bug  | S      | `fragments/saved_replies.templ:67` unused by any editor                          | A settings section whose data nothing uses                                 |
| 18  | Issue template front matter leaks into bodies; PR template path is exact-case only       | bug  | S      | `code_service_refs.go:142-215`                                                   | Imported GitHub repos get YAML in every issue; PR templates missing        |
| 19  | Phones have no search, create or Explore entry in the header                             | gap  | S      | `palette.templ:11` `hidden md:flex`; `layout.templ:153,160`                      | Below 768px the header can't search or create                              |
| 20  | Hover-only controls and the PR Files tab at narrow widths (**unverified**)               | QoL  | S-M    | `pr_files.templ:111-112,457`; no `hover: none` rule                              | Touch users can't find line comments; tablet review is side-scrolling      |
| 21  | No drafts or autosave; 14 full reloads on issue and PR pages                             | QoL  | M      | no draft storage; `pull_detail.templ:141,197,201,334` etc.                       | Half-written comments are lost                                             |
| 22  | Line comments and review summary are plain textareas                                     | QoL  | S      | `line_comments.templ:72,102,238`; `review_dialog.templ:61`                       | No paste-to-upload or preview where review happens                         |
| 23  | No @mention or #ref autocomplete                                                         | gap  | M      | no wiring in `markdown_editor.templ`; palette endpoints exist                    | Mistyped mentions silently notify no one                                   |
| 24  | Every time shown in UTC; relative times go stale                                         | QoL  | S      | `view/timefmt/timefmt.go:12`                                                     | Users outside UTC convert every timestamp                                  |
| 25  | Empty repo has no push instructions; thin first run                                      | QoL  | S      | `repo.templ:212-218`, `home.templ:272`                                           | The most common first step has no guidance                                 |
| 26  | Focus lost after in-place HTMX swaps (**unverified**)                                    | QoL  | M      | `issue_detail.templ:263-264` swaps its own trigger                               | Keyboard and screen-reader users lose their place                          |
| 27  | No site-wide keyboard shortcuts or `?` help                                              | gap  | M      | `j`/`k`/`?` only in `notifications.templ:555-569`                                | No keyboard path between issues, PRs and code                              |
| 28  | Repo switcher runs up to 2 queries per private sibling repo on every repo page           | bug  | M      | `base_page.go:108`; `repo_service.go:233-244`                                    | Page latency grows linearly with org size                                  |
| 29  | Discussions list unbounded with 2 queries per row                                        | bug  | M      | `discussion_store.go:93-117`                                                     | Discussions page degrades linearly                                         |
| 30  | Branch protection can't require resolved threads, signatures, code owners or push lists  | gap  | M-L    | `model/branch_protection.go:48-56`; specs' Out of scope                          | Shipped threads and signatures can't be enforced                           |
| 31  | Webhooks lack synchronize, comment, ref and ping events; push payload thin               | gap  | M      | 19 `Dispatch(` sites; `docs/webhooks.md:93-96,169`                               | External CI and bots can't react to PR updates                             |
| 32  | JSON API has no read side for branches, commits, contents; lists unpaged                 | gap  | M      | `router.go:538-541`; `issue_handler.go:32-48`                                    | Integrations can't read code; >500 issues truncated                        |
| 33  | Org rename breaks `docker pull` for its packages                                         | bug  | M      | `docs/package-registry.md:116`; `org_rename.go:24`                               | One rename breaks every pipeline that pulls the org's images               |
| 34  | No bulk actions on issue and PR lists                                                    | gap  | M-L    | no checkboxes or bulk route                                                      | Triage is one issue at a time                                              |
| 35  | No fork sync                                                                             | gap  | M      | `router.go:263,634`                                                              | Fork contributors catch up by hand                                         |
| 36  | CI secrets and runners have no org scope                                                 | gap  | M      | `139_create_ci_secrets.sql`, `137_create_ci_runners.sql:3`                       | Same secret pasted into every repo                                         |
| 37  | Teams can't be reviewers; team-only members missing from pickers                         | gap  | M      | `docs/organizations.md:176-177`                                                  | Team-granted members can't be assigned or asked to review                  |
| 38  | No rebase merge or allowed-methods setting; no delete branch after merge                 | gap  | S-M    | `docs/pr-merge.md:20-24`                                                         | Linear-history teams rebase by hand; branches pile up                      |
| 39  | Push mirrors not built                                                                   | gap  | L      | `docs/repo-mirrors.md:5`                                                         | Off-site copies need scripts                                               |
| 40  | LFS accepts pushes with missing objects                                                  | gap  | M      | `docs/git-lfs.md:62,86-89`                                                       | Clones get pointer files with no content                                   |

Ranked by stream (below), then by value within each stream, so a ticket's number is its rank.

## Suggested work streams

1. **Lock the doors (01–08).** Mostly S, and 01–03 are real exposures on a default install: a forgeable superadmin
   session, broken large HTTP clones, and a review rule that can be bypassed. Ship 01, 02 and 04 first as one small
   hardening PR, then 03.
2. **Self-hoster operations (09–13).** Upgrades, background jobs, retention and CI guards. Cheap, and each one is a
   support ticket waiting to happen once people run Cloudzilla for months rather than days.
3. **Tell the right people (14–18).** Notifications, email and two small bugs in shipped features (saved replies,
   templates). These finish features that already look done in the UI.
4. **Phones, touch and editors (19–27).** The 9.5 programme scored desktop at 1440 only. 19 is a one-day fix with large
   reach; 21–23 make the most-used write surfaces stop losing work. Pair it with the ticket 22 re-score, and add 390 and
   820 widths to that re-score.
5. **Scale and forge depth (28–40).** Fix the two N+1 paths (28, 29) before orgs grow. Then the feature depth expected
   of a forge: branch protection (30, after 03), webhook and API coverage (31, 32), and the rest in whatever order users
   ask for.

## Considered, not ticketed

Real but lower value, or larger than the evidence justifies today. Each is verified absent:

- WebAuthn and passkeys (TOTP only), L.
- Username rename (`settings.templ:89-90` "Usernames can't be changed"), L.
- Maintainer pushes to a fork PR's branch (cross-repo-PR spec, Out of scope), L.
- SAML group mapping (`docs/sso.md:183`), M.
- Admin pages for repos and orgs, and a read API for the audit log, M.
- Issue dependencies, M.
- `cz` commands for releases, runs and `pr checkout`, M.
- Commit and compare diffs lack the PR diff's controls; no diff expands context, M.
- Merge queue, reply-by-email, Pages hosting, i18n message catalogue, each L.

## Already present (so nobody re-checks)

Saved replies (data only, see 17), reactions, PR auto-merge, template repos, archive, transfer, pull mirrors, webhook
delivery log with redeliver, email digests, instance and code search, backup and restore, audit log, rate limits,
`/healthz` and `/readyz`, Prometheus metrics, TOTP with backup codes, deploy keys, teams, org webhooks, skip link,
reduced motion, notification triage with `j`/`k`, a `t` file finder on repo and tree. `docs/configuration.md`, `docs/cli.md`
and `docs/api-reference.md` match the code, except two undocumented routes: `POST /api/admin/recovery-contact` and
`DELETE /api/gists/{id}/star`.

## Out of Scope

Implementing any of the above. This spec and its tickets exist for triage.

## Comments

**Claude, 2026-12-12:** All five streams shipped: #367 (01–08), #368 (09–13), #369 (14–18), #370 (19–27) and #371
(28–40). 39 tickets are `done`. Two decisions stand as made:

- **06 is `wontfix`.** The per-account login throttle was built and then reverted, because anyone who knows an
  account's email could keep its password sign-in locked by failing once an hour. Only the per-IP limit applies, so
  credential stuffing spread across many IPs still has no per-account ceiling. Revisit with a design that slows guesses
  without locking out the owner (a CAPTCHA step-up, or lockouts that spare a known device).
- **12 shipped without the nightly backup job.** The maintainer dropped it. The real `pg_dump`/`pg_restore` round trips
  run locally only, as `docs/testing.md` says.

Follow-up: ticket 23 left team mentions in the `@` autocomplete waiting on ticket 37, which has since shipped. That
work runs as its own ticket. Ticket 22 of the desktop 9.5 spec (wave 4 re-score) is still open and outside this spec.
