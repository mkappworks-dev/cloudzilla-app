# Desktop UI/UX to 9.5

Created: 2026-11-06
Category: enhancement
Status: ready-for-agent

## Problem

A desktop-only audit of the 86 mocks in `mockups/` against the shipped templ pages, plus scoring by two independent
reviewers (Claude and Codex), puts the real app at **7.0/10** on desktop. Interaction feedback, edge states,
accessibility and feature completeness pull it down; visual design and dark mode are already strong. Mobile is out of
scope for this effort.

Evidence: [audit.md](./audit.md) (drift, mock-only features, bugs). Feature mocks:

- [`../2026-11-06-pr-review-flow/`](../2026-11-06-pr-review-flow/) — review dialog, merge box states, drafts, suggestions
- [`../2026-11-06-issue-pr-list-filters/`](../2026-11-06-issue-pr-list-filters/) — qualifiers, filter menus, pagination
- [`../2026-11-06-ci-pipelines/`](../2026-11-06-ci-pipelines/) — runs list, run detail + log viewer, PR checks
- [`../2026-11-06-package-registry/`](../2026-11-06-package-registry/) — container + generic packages
- [`../2026-11-06-security-signing-secrets/`](../2026-11-06-security-signing-secrets/) — signed commits, secret scanning

Each mock folder has a `README.md` with the routes it assumes, backend gaps and open questions. Compiled CSS and
screenshots are gitignored. To view a mock, build its CSS, serve the repo root and open the page:

```sh
bin/tailwindcss -i .scratch/<folder>/mock-input.css -o .scratch/<folder>/mock.css
python3 -m http.server 8000   # then /.scratch/<folder>/mock.html
```

## Scores (desktop, equal-weight mean of 8 dimensions)

| Dimension                | Real now | After wave 1 | After wave 2 | After wave 3 | After polish (22) |
| ------------------------ | -------- | ------------ | ------------ | ------------ | ----------------- |
| Visual design            | 7.9      | 8.6          | 8.6          | 8.6          | 9.5               |
| Information architecture | 7.75     | 7.75         | 8.75         | 8.75         | 9.5               |
| Interaction & feedback   | 6.0      | 7.5          | 8.0          | 8.0          | 9.5               |
| Empty / error / edge     | 6.2      | 7.1          | 7.9          | 7.9          | 9.5               |
| Accessibility            | 6.6      | 7.4          | 8.4          | 8.4          | 9.5               |
| Content & microcopy      | 6.85     | 8.2          | 8.2          | 8.2          | 9.5               |
| Dark mode                | 8.25     | 8.25         | 8.25         | 8.25         | 9.5               |
| Feature completeness     | 6.2      | 6.2          | 7.6          | 9.4          | 9.5               |
| **Overall**              | **7.0**  | **7.6**      | **8.2**      | **8.4**      | **9.5**           |

Each column adds only the gains the tickets below claim, so the scoped work reaches about 8.4. The last point comes from
ticket 22: re-score with both reviewers after each wave and turn every finding under 9.5 into a ticket. Gains are the
reviewers' estimates, not measurements.

Mocks score 7.0; mock↔real fidelity 7.6 (Claude 7.0, Codex 8.2). The mocks track (ticket 20; 21 was dropped) targets 9.5 for both.

Measured so far (mean of both reviewers; details under Comments): 7.0 baseline, **7.63** after wave 1, **7.42** after
wave 2, **8.20** after wave 3 (Claude 7.88, Codex 8.53), **8.67** after wave 4 (Claude 8.41, Codex 8.94), **8.70**
after wave 5 (Claude 8.44, Codex 8.97), **8.89** after wave 6 (Claude 8.63, Codex 9.16), **8.31** after wave 7 (Claude 8.13, Codex 8.50). The wave 2–7 passes
used full-page shots of every state and both reviewers saw all of them, so they are stricter than wave 1's. No dimension
reached 9.5 with either reviewer; the wave 6 findings are tickets 71–78 and the wave 7 findings are tickets 79–97. Wave
7's drop is not a regression: its harness was rebuilt after the wave 6 scripts were lost (128 states, not 164), and both
reviewers scored stricter on small text, icon-only controls and cross-screen consistency (see its Comments entry). Wave
9 scored **8.63** with one reviewer (Claude Opus 5.5) over wave 7's capture plus 17 states; per-page scores, the wave 8
check and the ticket grouping are in [audit.md](./audit.md#wave-9-re-score-2026-12-14), the findings are tickets 99–108. Wave 10 scored **8.46** with two reviewers (Claude 8.38, Codex 8.53) over 161 states; the page scores, the check of tickets 99–118 and the grouping are in [audit.md](./audit.md#wave-10-re-score-2026-12-15), the findings are tickets 119–137.

## Run order

The current order, updated after each re-score. Rows in one step run as parallel sessions; a ticket also waits for its
**Depends on**. Ticket numbers stay IDs.

| Step | Tickets                    | Runs as                                         | Status                                      |
| ---- | -------------------------- | ----------------------------------------------- | ------------------------------------------- |
| ✅    | 00–14, 20, 22 (waves 1–2), 23–26, 28–33, 35–40 | —                  | merged (24, 32, 33, 38, 39: #291–#295; 25, 31, 35, 36, 37, 40: #296–#301; 26, 28: #303, #304; 29: #302) |
| ✅    | 27, 34, 15                 | built from their specs in `.scratch/2026-11-12-edit-and-release-workflows/`, `.scratch/2026-11-12-unfinished-settings-surfaces/` and `.scratch/2026-11-12-repo-rename/` | merged (#308–#326) |
| ✅    | 16, 17, 18, 19             | spec sessions any time; builds here             | merged (#327, #330, #331, #333) |
| ✅    | 22 (wave 3)                | after 19                                        | re-scored at 8.20; polish in `fix/uiux-polish-wave-3` |
| ✅    | 41–50 (wave 4 polish)      | 42 and 46 built from their specs                | merged (41, 43–45, 48–50: #354; 46: #355; 42: #356); 47 in `fix/search-and-filter-feedback` |
| ✅    | 22 (wave 4)                | after step 9                                    | re-scored at 8.67; polish in `fix/uiux-polish-wave-4` |
| ✅    | 53–61 (wave 5 polish)      | one branch and PR, `fix/uiux-polish-wave-5`, a commit per ticket: 53 → 61 in number order | merged (#375), ticket 62 (VoiceOver pass) included |
| ✅    | 22 (wave 5)                | after step 11                                   | re-scored at 8.70; merged (#376) |
| ✅    | 63–70 (wave 6 polish)      | one branch and PR, `fix/uiux-polish-wave-6`, a commit per ticket: 63 → 70 in number order | merged (#377; 70: Packages settings section only) |
| ✅    | 22 (wave 6)                | after step 13                                   | re-scored at 8.89; merged (#378)            |
| ✅    | 71–78 (wave 7 polish)      | one branch and PR, `fix/uiux-polish-wave-7`, a commit per ticket: 71 → 78 in number order | merged (#380, with a test fix for the select attribute order) |
| ✅    | 22 (wave 7)                | after step 15                                   | re-scored at 8.31 (scored at ef56630f); merged (#381) |
| ✅    | 79–98 (wave 8 polish)      | six branches and PRs, grouped by the files they touch (table under Polish findings), a commit per ticket in number order; `fix/controls-and-dark-surfaces` (84, 85, 86, 91) first, the other five in parallel after it | merged (#383–#390; 98 opened and fixed in #390) |
| ✅    | 22 (wave 9)                | after step 17                                   | re-scored at 8.63 (one reviewer, scored at 1b30b181); see audit.md |
| ✅    | 99–108 (wave 9 polish)     | four branches and PRs, grouped by the code they touch (table under Polish findings), a commit per ticket in number order; all four in parallel | merged (#392–#395); post-merge follow-ups 109–118 merged (#396–#401) |
| ✅    | 22 (wave 10)               | after step 19                                   | re-scored at 8.46 (two reviewers, scored at 6ef1050e); see audit.md |
| 21   | 119–137 (wave 10 polish)   | six branches and PRs, grouped by the code they touch (table under Polish findings), a commit per ticket in number order; all six in parallel, 125 (disabled style) before 120 | `ready-for-agent` |
| ✅    | 109–117 (wave 9 review)    | four branches and PRs from the post-merge review of #392–#395; each PR adds its own tickets | merged (#397–#400; 109, 110, 117 measured, no code change) |
| ✅    | 118 (last-commit walk)     | one branch and PR, `fix/last-commit-shared-walk`; the ticket lands with its PR | one shared walk, 97.6 s → 9.8 s (10×) |
| —    | 21 mock generator          | —                                               | wontfix: mocks stay hand-written            |

Polish tickets update the hand mocks in `mockups/` in the same PR as the page (ticket 21, the generator, is `wontfix`).

## Plan

One ticket = one PR = one branch = one worktree = one Claude Code session. Branch and worktree names follow
CLAUDE.md. Create each worktree fresh from `origin/main`:

```sh
git fetch origin && git worktree add .worktrees/<type>+<slug> -b <type>/<slug> origin/main
```

Ticket 00 must merge first: worktrees branch from `origin/main`, so these tickets and mocks are invisible to them
until committed there.

Ticket numbers are IDs, not an order. Start a ticket once every ticket in **Depends on** has merged. **Step** is the
earliest point it can start: rows with the same step can run as parallel sessions. Within a step, take wave 1 first,
because the waves are ordered by score gain per effort.

### Wave 1 — quick wins (≈7.0 → 7.6)

Small PRs, under a day each.

| Step | #   | Ticket                      | Branch                            | Depends on     | Gain                        |
| ---- | --- | --------------------------- | --------------------------------- | -------------- | --------------------------- |
| 0    | 00  | Commit plan and mocks       | `tech/uiux-plan-and-mocks`        | —              | —                           |
| 1    | 01  | Merge box permissions       | `fix/pr-merge-box-permissions`    | 00             | Interaction +0.3            |
| 1    | 02  | htmx loading states, toasts | `feat/htmx-loading-states`        | 00             | Interaction +1.0            |
| 1    | 03  | Shared LabelChip            | `feat/label-chip-component`       | 00             | Visual +0.4, A11y +0.3      |
| 1    | 04  | Avatar/initials consistency | `fix/avatar-initials-consistency` | 00             | Visual +0.3                 |
| 2    | 05  | List display bugs           | `fix/account-list-display-bugs`   | 03, 04         | Edge +0.6                   |
| 2    | 06  | htmx fragment parity        | `fix/htmx-fragment-parity`        | 02             | Interaction +0.2, Edge +0.3 |
| 2    | 07  | Accessibility quick fixes   | `fix/a11y-quick-fixes`            | 01             | A11y +0.5                   |
| 3    | 08  | Copy pass                   | `tech/ui-copy-pass`               | 04, 05, 06, 07 | Content +1.35               |
| 3    | 23  | Same-page reload, dialog scroll | `fix/settings-redirect-dialog-scroll` | 06        | Interaction +0.2, Edge +0.2 |

### Wave 2 — core workflows (≈7.6 → 8.2)

| Step | #   | Ticket                     | Branch                           | Depends on | Gain                            |
| ---- | --- | -------------------------- | -------------------------------- | ---------- | ------------------------------- |
| 1    | 14  | Superadmin admin mode      | `fix/superadmin-settings-access` | 00         | IA +0.2                         |
| 2    | 13  | Notifications triage       | `feat/notifications-triage`      | 02         | IA +0.3, Features +0.2          |
| 3    | 09  | PR review flow             | `feat/pr-review-flow`            | 01, 02, 07 | Features +0.8, Interaction +0.5 |
| 3    | 11  | Error recovery             | `fix/form-error-recovery`        | 02, 06     | Edge +0.8                       |
| 3    | 12  | Accessibility gate         | `tech/a11y-axe-gate`             | 07         | A11y +1.0                       |
| 4    | 10  | Issue & PR list filters    | `feat/issue-pr-list-filters`     | 03, 05, 08 | Features +0.4, IA +0.5          |

### Wave 3 — roadmap features (≈8.2 → 8.4)

Each starts with `/grill-with-docs` and `/to-spec` inside its mock folder, then `/to-tickets`; the ticket here only
tracks the effort. The spec sessions can start at step 1; the build PRs come after wave 2.

| Step | #   | Ticket                     | Branch (first PR)                    | Depends on | Phase     | Gain          |
| ---- | --- | -------------------------- | ------------------------------------ | ---------- | --------- | ------------- |
| 1    | 15  | Repository rename          | `feat/repo-rename`                   | 00         | —         | Features +0.2 |
| 1    | 16  | Signed commit verification | `feat/phase-17.2-signed-commits`     | 00         | 17.2      | Features +0.3 |
| 1    | 17  | Secret scanning            | `feat/phase-17.3-secret-scanning`    | 00         | 17.3      | Features +0.3 |
| 1    | 18  | CI pipelines (Actions tab) | `feat/phase-18.1-ci-runner`          | 00         | 18.1–18.3 | Features +0.6 |
| 1    | 19  | Package registry           | `feat/phase-16.1-container-registry` | 00         | 16.1–16.2 | Features +0.4 |

### Polish findings (ticket 22)

Opened by the wave 1 re-score. All `needs-triage`; each is one PR and one session like the rest.

| Step | #   | Ticket                                      | Branch                                | Depends on | Gain                           |
| ---- | --- | ------------------------------------------- | ------------------------------------- | ---------- | ------------------------------ |
| 1    | 24  | Home priority, heatmap text alternative     | `fix/home-priority-heatmap-text`      | —          | Visual +0.2, A11y +0.2         |
| 1    | 25  | Keyboard and ARIA for custom widgets        | `fix/widget-aria-patterns`            | 24         | A11y +0.5                      |
| 1    | 26  | Gist scope, privacy wording, revision copy  | `fix/gist-scope-and-wording`          | —          | IA +0.2, Content +0.3          |
| 1    | 29  | Dark surface elevation                      | `fix/dark-surface-elevation`          | —          | Dark +0.5, Visual +0.1         |
| 1    | 31  | Heading, timestamp, excerpt consistency     | `tech/ui-consistency-sweep`           | —          | Visual +0.2, Content +0.2      |
| 2    | 27  | Edit conflict, branch commits, release assets | `feat/edit-and-release-workflows`   | 11         | Features +0.4, Edge +0.2       |
| 2    | 28  | Navigation context, search peers, explore   | `feat/navigation-context-and-discovery` | 14       | IA +0.4, Features +0.2         |
| 3    | 30  | Merged-PR summary, merge confirmation       | `fix/pr-merge-accuracy`               | 09         | Interaction +0.3, Edge +0.2    |

Opened by the wave 2 re-score. All `needs-triage`.

| Step | #   | Ticket                                          | Branch                                 | Depends on | Gain                          |
| ---- | --- | ----------------------------------------------- | -------------------------------------- | ---------- | ----------------------------- |
| 1    | 32  | Merged PRs keep their commits and diff          | `fix/merged-pr-keeps-diff`             | —          | Edge +0.3, Features +0.2      |
| 1    | 33  | Inline field validation and recovery            | `fix/inline-validation-recovery`       | —          | Edge +0.4, A11y +0.2          |
| 1    | 34  | Unfinished settings surfaces                    | `feat/unfinished-settings-surfaces`    | —          | Features +0.5, Content +0.1   |
| 1    | 35  | Notifications inbox follow-ups                  | `fix/notifications-inbox-followups`    | —          | Interaction +0.2              |
| 1    | 36  | Destructive actions: prominence, confirmation   | `fix/destructive-action-confirmation`  | 31         | Interaction +0.3, Visual +0.1 |
| 1    | 37  | PR merge box: dismiss, resolve, viewer state    | `feat/pr-merge-box-actions`            | 32         | Features +0.3, Interaction +0.2 |
| 1    | 38  | Account issue and PR lists use the qualifier bar | `feat/account-lists-qualifier-bar`    | —          | IA +0.2, Features +0.1        |
| 1    | 39  | Commit identity, pulse and blame presentation   | `fix/history-identity-pulse-blame`     | —          | Content +0.2, Visual +0.1     |
| 1    | 40  | Admin console follow-ups                        | `fix/admin-console-followups`          | —          | Content +0.1, IA +0.1         |

Opened by the wave 3 re-score.

| Step | #   | Ticket                                                    | Branch                              | Depends on | Gain                                   |
| ---- | --- | --------------------------------------------------------- | ----------------------------------- | ---------- | -------------------------------------- |
| 9    | 41  | Gist reuse actions and comments                           | `feat/gist-reuse-and-comments`      | —          | Features +0.3, Interaction +0.1        |
| 9    | 42  | PR review threads, viewed files, blocker summary          | `feat/pr-review-threads`            | —          | Features +0.4, Interaction +0.3, IA +0.1 |
| 9    | 43  | Compare preview on a new pull request                     | `feat/pull-new-compare-preview`     | —          | Features +0.2, Content +0.1            |
| 9    | 44  | Add a file matches the edit page                          | `feat/new-file-commit-parity`       | —          | Features +0.2, Visual +0.1             |
| 9    | 45  | Rendered Markdown blobs, release notes, compact commits   | `feat/markdown-rendering-history`   | —          | Features +0.2, Visual +0.1, IA +0.1    |
| 9    | 46  | Account, org and repo navigation consistency              | `fix/navigation-consistency`        | —          | IA +0.5, Visual +0.1                   |
| 9    | 47  | Palette matching, filter menus, out-of-range pages        | `fix/search-and-filter-feedback`    | —          | Interaction +0.2, Edge +0.2, Features +0.1 |
| 9    | 48  | Visible labels, status names, chart alternatives          | `fix/a11y-labels-status-charts`     | —          | A11y +0.6, Content +0.1                |
| 9    | 49  | Visual consistency and dark-mode tokens                   | `fix/visual-and-dark-tokens`        | —          | Dark +0.4, Visual +0.3                 |
| 9    | 50  | Recovery contact, overdue milestones, empty states, counts | `fix/edge-and-content-followups`   | —          | Edge +0.4, Content +0.2, Interaction +0.1 |

Opened by the wave 4 re-score. All `ready-for-agent` after triage on 2026-12-13, and shipped as one branch and PR with a
commit per ticket; Depends on is the commit order.

| Step | #   | Ticket                                                    | Branch                                  | Depends on | Gain                                   |
| ---- | --- | --------------------------------------------------------- | --------------------------------------- | ---------- | -------------------------------------- |
| 11   | 53  | Pull request compare gate, conflicting paths, closed states | `fix/uiux-polish-wave-5` | —          | Interaction +0.2, Edge +0.2, Features +0.2 |
| 11   | 54  | One timestamp style and time zone                         | `fix/uiux-polish-wave-5` | 53         | Content +0.2, Visual +0.1              |
| 11   | 55  | Repository rows, avatar stacks, primary actions           | `fix/uiux-polish-wave-5` | 53, 54     | Visual +0.4                            |
| 11   | 56  | Bulk actions toolbar                                      | `fix/uiux-polish-wave-5` | —          | Interaction +0.2                       |
| 11   | 57  | Activity grouping and notification indicators             | `fix/uiux-polish-wave-5` | 54         | IA +0.2, Dark +0.1                     |
| 11   | 58  | Secret alert counts and the allow actions                 | `fix/uiux-polish-wave-5` | —          | Interaction +0.1, Content +0.1         |
| 11   | 59  | Password recovery without email or a contact              | `fix/uiux-polish-wave-5` | —          | Edge +0.2                              |
| 11   | 60  | Code editor for web edits                                 | `fix/uiux-polish-wave-5` | —          | Features +0.2, Interaction +0.1        |
| 11   | 61  | Names for icon-only controls, status text for CI icons    | `fix/uiux-polish-wave-5` | 55, 56     | A11y +0.4                              |
| —    | 62  | VoiceOver pass over repo home, a pull request, an Actions run | —                     | 61         | A11y +0.1                              |

Opened by the wave 5 re-score. All `ready-for-agent` after triage on 2026-12-13, and shipped as one branch and PR with a
commit per ticket; Depends on is the commit order.

| Step | #   | Ticket                                                    | Branch                     | Depends on | Gain                                   |
| ---- | --- | --------------------------------------------------------- | -------------------------- | ---------- | -------------------------------------- |
| 13   | 63  | Merge box and header name every blocker                   | `fix/uiux-polish-wave-6`   | —          | Interaction +0.2, IA +0.1              |
| 13   | 64  | Repository heatmap prints its month labels twice          | `fix/uiux-polish-wave-6`   | —          | Visual +0.1                            |
| 13   | 65  | Contrast on label chips, disabled buttons and small badges | `fix/uiux-polish-wave-6`  | —          | A11y +0.3, Dark +0.1                   |
| 13   | 66  | Admin pages: copy that matches the instance, safer controls | `fix/uiux-polish-wave-6` | —          | Content +0.1, Features +0.1, Edge +0.1 |
| 13   | 67  | Consistent form markers, selection, menus and row chrome  | `fix/uiux-polish-wave-6`   | —          | Visual +0.2, Interaction +0.2          |
| 13   | 68  | Dependency graph: Ruby manifests and an honest empty state | `fix/uiux-polish-wave-6`  | —          | Features +0.1, Content +0.1            |
| 13   | 69  | A blocked secret alert says Blocked, and its activity folds | `fix/uiux-polish-wave-6` | —          | Edge +0.1, Content +0.1                |
| 13   | 70  | Wayfinding gaps and thin search results                   | `fix/uiux-polish-wave-6`   | —          | IA +0.2, Features +0.1                 |

Opened by the wave 6 re-score, all `needs-triage`. Proposed as one branch and PR with a commit per ticket.

| Step | #   | Ticket                                                    | Branch                     | Depends on | Gain                                   |
| ---- | --- | --------------------------------------------------------- | -------------------------- | ---------- | -------------------------------------- |
| 15   | 71  | Merge box: advisory rows say so, and the conflict row looks blocking | `fix/uiux-polish-wave-7` | — | Interaction +0.1, Content +0.1 |
| 15   | 72  | Run page: job status words beside the icons               | `fix/uiux-polish-wave-7`   | —          | A11y +0.1                              |
| 15   | 73  | Issue edit: one Save for the title and description        | `fix/uiux-polish-wave-7`   | —          | Interaction +0.1                       |
| 15   | 74  | Red only for irreversible actions                         | `fix/uiux-polish-wave-7`   | —          | Visual +0.1, Interaction +0.1          |
| 15   | 75  | Audit log: filters and rows in one time zone              | `fix/uiux-polish-wave-7`   | —          | Content +0.1                           |
| 15   | 76  | One select style, and invalid fields that look invalid    | `fix/uiux-polish-wave-7`   | —          | Visual +0.2, A11y +0.1                 |
| 15   | 77  | Copy feedback, the reauth error and small hint text       | `fix/uiux-polish-wave-7`   | —          | A11y +0.1, Content +0.1                |
| 15   | 78  | Milestones, releases, pagers and board cards              | `fix/uiux-polish-wave-7`   | —          | Visual +0.1, IA +0.1, Content +0.1     |

Opened by the wave 7 re-score, all `needs-triage`. Proposed as six branches and PRs, a commit per ticket in number order. The first lands before the others start, because it changes the shared tokens and components.

| Step | #   | Ticket                                                              | Branch                   | Depends on | Gain                                   |
| ---- | --- | ------------------------------------------------------------------- | ------------------------ | ---------- | -------------------------------------- |
| 17   | 79  | Issue edit: the title error sits at the title                       | `fix/work-item-page-polish` | —          | Interaction +0.1, Edge +0.1, A11y +0.1 |
| 17   | 80  | Run page: job detail, long names and durations                      | `fix/pr-and-run-page-polish` | —          | Interaction +0.1, Edge +0.1, Visual +0.1 |
| 17   | 81  | Counts that disagree across screens, and unlabeled scopes           | `fix/counts-labels-and-legends` | —          | IA +0.2, Content +0.2                  |
| 17   | 82  | Admin area: say where you are, what applies at once                 | `fix/admin-and-auth-polish` | —          | IA +0.1, Content +0.2, Interaction +0.1 |
| 17   | 83  | Audit log filters, sort icons and one time format                   | `fix/admin-and-auth-polish` | —          | Content +0.2, A11y +0.1, Visual +0.1   |
| 17   | 84  | Copy confirmation on commit rows, and icon-only controls            | `fix/controls-and-dark-surfaces` | —          | A11y +0.2, Interaction +0.1            |
| 17   | 85  | Forms: required marks, button order, verbs and disabled reasons     | `fix/controls-and-dark-surfaces` | —          | Interaction +0.1, A11y +0.1, Content +0.1 |
| 17   | 86  | Dark mode: surface steps, scrims, chips and disabled controls       | `fix/controls-and-dark-surfaces` | —          | Dark +0.2, A11y +0.1                   |
| 17   | 87  | Project board cards and milestone pages                             | `fix/work-item-page-polish` | —          | Visual +0.1, Content +0.1              |
| 17   | 88  | Pull request page: repeated status, thread resolve, diff gutters    | `fix/pr-and-run-page-polish` | —          | Visual +0.1, Interaction +0.2, A11y +0.1 |
| 17   | 89  | Releases, discussions and closed-state wording                      | `fix/work-item-page-polish` | —          | Content +0.2, Visual +0.1              |
| 17   | 90  | Sign-in recovery: forgot password, invalid links, register          | `fix/admin-and-auth-polish` | —          | Edge +0.2, Content +0.1                |
| 17   | 91  | Secondary text size and placeholder contrast                        | `fix/controls-and-dark-surfaces` | —          | A11y +0.2, Visual +0.1                 |
| 17   | 92  | Org, team and settings empty states that point to the next step     | `fix/settings-and-editor-polish` | —          | Edge +0.2, IA +0.1                     |
| 17   | 93  | Charts, heatmaps and dependency provenance                          | `fix/counts-labels-and-legends` | —          | Content +0.2, A11y +0.1                |
| 17   | 94  | Search, code search and the command palette                         | `fix/counts-labels-and-legends` | —          | IA +0.1, Content +0.1                  |
| 17   | 95  | Editor pages: gist, wiki, new file and release form                 | `fix/settings-and-editor-polish` | —          | Interaction +0.1, Content +0.1         |
| 17   | 96  | Branches page: default branch, creation and delete                  | `fix/settings-and-editor-polish` | —          | IA +0.1, Interaction +0.1              |
| 17   | 97  | Settings pages that don't say what an action does                   | `fix/settings-and-editor-polish` | —          | Content +0.2                           |

Opened by the wave 9 re-score, all `ready-for-agent`. Four branches and PRs, a commit per ticket in number order; they
share no files, so all four run in parallel.

| Step | #   | Ticket                                                              | Branch                           | Depends on | Gain                         |
| ---- | --- | ------------------------------------------------------------------- | -------------------------------- | ---------- | ---------------------------- |
| 19   | 99  | File list and blob header name the wrong last commit after a merge  | `fix/wave-9-data-accuracy`       | —          | Content +0.1, Edge +0.1      |
| 19   | 100 | Contributors with equal commits swap places on every load           | `fix/wave-9-data-accuracy`       | —          | Content +0.1                 |
| 19   | 101 | Gist files count one line too many                                  | `fix/wave-9-data-accuracy`       | —          | Content +0.05                |
| 19   | 102 | Projects list says "in Done" for a count of closed items            | `fix/wave-9-data-accuracy`       | —          | Content +0.1, IA +0.05       |
| 19   | 103 | Forms that ticket 85's conventions didn't reach                     | `fix/wave-9-forms-and-content`   | —          | Visual +0.1, Interaction +0.1 |
| 19   | 104 | New pull request with a head branch that doesn't exist              | `fix/wave-9-pr-compare-and-diff` | —          | Edge +0.1, Content +0.05     |
| 19   | 105 | Diff expanders are bare chevrons, and the hunk header goes stale    | `fix/wave-9-pr-compare-and-diff` | —          | A11y +0.05, Interaction +0.1 |
| 19   | 106 | Search drops stop words and single letters; unknown type shows zeros | `fix/wave-9-search-and-counts`  | —          | Edge +0.1, Content +0.05     |
| 19   | 107 | The bell and the pull request tab count something other than their page | `fix/wave-9-search-and-counts` | —        | IA +0.1, Content +0.1        |
| 19   | 108 | Comment timestamps, "−0" counts and a release heading               | `fix/wave-9-forms-and-content`   | —          | Content +0.1, Visual +0.05   |

Opened by the post-merge review of #392–#395 (read-only, one Sonnet reviewer per PR). Each branch's PR added its own
tickets, so the files arrived with the fixes.

| Step | #   | Ticket                                                                 | Branch                             | Result                         |
| ---- | --- | ---------------------------------------------------------------------- | ---------------------------------- | ------------------------------ |
| ✅   | 109 | Bell unread count cost                                                 | `tech/wave-9-query-cost`           | measured 0.8 ms, no change     |
| ✅   | 110 | Search parses the tsquery per ranked row                               | `tech/wave-9-query-cost`           | measured ~1 ms, no change      |
| ✅   | 111 | Count edge-case tests                                                  | `tech/wave-9-query-cost`           | tests added (#400)             |
| ✅   | 112 | Pull create compares twice; a failed branch listing skips the check    | `fix/wave-9-pull-create`           | fixed (#399)                   |
| ✅   | 113 | `highlightTime` back to a constant                                     | `fix/wave-9-pull-create`           | fixed (#399)                   |
| ✅   | 114 | Gist and wiki form footers                                             | `fix/wave-9-form-and-table-polish` | fixed (#397)                   |
| ✅   | 115 | Contributor row with no line changes                                   | `fix/wave-9-form-and-table-polish` | fixed (#397)                   |
| ✅   | 116 | One contributor tie-break order                                        | `fix/wave-9-insights-followups`    | fixed (#398)                   |
| ✅   | 117 | Last-commit walk benchmark                                             | `fix/wave-9-insights-followups`    | 134 s on main vs 304 s before #393; opened 118 |
| ✅   | 118 | Wide listing walks the whole history per untouched entry               | `fix/last-commit-shared-walk`      | 10× faster (97.6 s → 9.8 s)    |

Opened by the wave 10 re-score, all `ready-for-agent`. Six branches and PRs, a commit per ticket in number order; they
share no files, so all six run in parallel (125's disabled style goes before 120's use of it).

| Step | #   | Ticket | Branch | Depends on | Gain |
| ---- | --- | ------ | ------ | ---------- | ---- |
| 21   | 119 | Pull request conversation shows why it is blocked only after the timeline | `fix/wave-10-pull-requests` | — | IA +0.1, Content +0.05 |
| 21   | 120 | New pull request repeats one error three times and stops at dead ends | `fix/wave-10-pull-requests` | 125 | Edge +0.1, Content +0.1, Interaction +0.05 |
| 21   | 121 | Review dialog shows its error before any mistake, and expander wording differs | `fix/wave-10-pull-requests` | — | Content +0.05, A11y +0.05 |
| 21   | 122 | The account Pull requests count and its default list disagree | `fix/wave-10-pull-requests` | — | IA +0.05, Content +0.05 |
| 21   | 123 | Copy buttons confirm with a tick only | `fix/wave-10-controls-and-feedback` | — | A11y +0.1, Interaction +0.05 |
| 21   | 124 | Pages with two Edit buttons, two Settings entries and repeated facts | `fix/wave-10-controls-and-feedback` | — | IA +0.1, Visual +0.05 |
| 21   | 125 | Disabled buttons look unfinished, and some destructive actions look like neutral ones | `fix/wave-10-controls-and-feedback` | — | Visual +0.1, Interaction +0.1 |
| 21   | 126 | The project card move control looks like a drag handle, and project delete is an unlabelled icon | `fix/wave-10-controls-and-feedback` | — | Interaction +0.1, A11y +0.05 |
| 21   | 127 | Editing an issue leaves a live comment composer next to the edit | `fix/wave-10-content-and-forms` | — | Interaction +0.1 |
| 21   | 128 | Sign-in dead ends say "ask an administrator" without saying who or what to do | `fix/wave-10-content-and-forms` | — | Content +0.1 |
| 21   | 129 | Admin Runners and Admin mode copy is raw or ambiguous | `fix/wave-10-content-and-forms` | — | Content +0.1 |
| 21   | 130 | Empty states that name the problem and not the next step | `fix/wave-10-content-and-forms` | — | Edge +0.1 |
| 21   | 131 | Gist pages show a raw hex id, and fork shows no source | `fix/wave-10-content-and-forms` | — | Content +0.05, IA +0.05 |
| 21   | 132 | Activity rows say "opened #N" for issues and pull requests, and long names wrap mid-word | `fix/wave-10-dashboard-insights-search` | — | Content +0.1, Visual +0.05 |
| 21   | 133 | Heatmap legends are cramped, and Pulse and Contributors labels mislead | `fix/wave-10-dashboard-insights-search` | — | Visual +0.05, Content +0.05, A11y +0.05 |
| 21   | 134 | All-results search lists 20 issues before one user, and the stop-word message is odd | `fix/wave-10-dashboard-insights-search` | — | IA +0.1, Content +0.05 |
| 21   | 135 | Mentions and label chips look different in light and dark | `fix/wave-10-colour-parity` | — | Dark +0.1, A11y +0.05 |
| 21   | 136 | Long job names truncate in the run page and the log has no failure marker | `fix/wave-10-actions-and-refs` | — | Edge +0.1, Interaction +0.05 |
| 21   | 137 | Tags are deleted with an icon and branches with a word, and the tag field hint is a real tag | `fix/wave-10-actions-and-refs` | — | Visual +0.05, A11y +0.05 |

### Mocks track

| Step | #   | Ticket                    | Branch                     | Depends on | Gain                            |
| ---- | --- | ------------------------- | -------------------------- | ---------- | ------------------------------- |
| 1    | 20  | Mock drift and COVERAGE   | `tech/mockups-drift-fixes` | 00         | Mocks 7.0 → 8.3, fidelity → 8.8 |
| 2    | 21  | Generate mocks from templ | `tech/mockgen`             | 20         | Mocks → 9.5, fidelity → 9.5     |

### Polish loop

| Step           | #   | Ticket              | Branch                     | Depends on                        | Gain                  |
| -------------- | --- | ------------------- | -------------------------- | --------------------------------- | --------------------- |
| after each wave | 22 | Re-score and polish | `fix/uiux-polish-wave-<n>` | the wave's last ticket (08, 10, 19) | Closes the gap to 9.5 |

Rules for every UI ticket:

- Update the standing mocks in `mockups/` (served by `make mockups`) in the same PR wherever the change is visible
  there: the page's `.html`, `shell.js` for header, subnav or footer changes, `COVERAGE.md` when a state gains or loses
  a mock, `index.html` for a new page. Copy classes from the templ, and check the mock under `make mockups`. A change
  with nothing the mocks draw (server-only, or an unmocked state already listed in `COVERAGE.md`) says so in the PR.
- `.scratch/` feature mocks are design input, not served by `make mockups`. When a feature from one ships (09, 10,
  15–19), its pages get standing mocks in `mockups/` in the PR that ships them.
- Every visual check, of the mock and of the real page, covers **both light and dark mode** at 1440px, and the PR
  evidence shows both.

## Hotspot files

Two tickets editing these at once will conflict, so **Depends on** orders every pair that shares one.

- `internal/view/layout/layout.templ` — 04 (header initials), 05 (bell badge), 08 (footer)
- `components/pr_list_row.templ`, `components/issue_list_row.templ` — 03, 05, 10
- `pages/account_pulls.templ`, `pages/account_issues.templ` — 03, 05, 08, 10
- `components/mergeability_box.templ`, `pages/pull_detail.templ` — 01, 07, 09

## Verification harness

Desktop screenshots of every mock/real pair at 1440px, in **both light and dark mode** (Playwright `colorScheme`
`'light'` and `'dark'`), against a seeded throwaway server:

1. `docker run -d --name czui-pg -e POSTGRES_DB=czui -e POSTGRES_USER=cloudzilla -e POSTGRES_PASSWORD=test -p <port>:5432 postgres:18-alpine`
2. `cz-admin migrate` and `cz-admin seed` with `CZ_DATABASE_DSN` pointing at it (seed takes ~2 min), then run the server
   with a unique `CZ_SERVER_PORT`, `CZ_GIT_SSH_PORT` and `CZ_AUTH_COOKIE_NAME`.
3. `node mockups/server.js <port>` for the mocks.
4. Sign in as `admin@example.test` / `cloudzilla-seed`. The seeded superadmin owns `siteadmin/rusty-meadow` and the
   `paper-planes` org; use those for owner-only pages, `ada-silva/hollow-atlas` for busy repo pages.

## Comments

2026-11-06: added 23 (same-page `HX-Redirect` does not reload; `components.Dialog` does not scroll), found in
#270's live check.

2026-11-06: lanes replaced by **Depends on** and **Step**. Added 05 → 04 (`layout.templ`), 09 → 07
(merge box) and 10 → 08 (account pages) so tickets sharing a hotspot file never run at once.

2026-11-06 (triage): Wave 1 tickets (01–08), 11–13, 20 and 22 are `ready-for-agent`. 09, 10, 15–19 and 21 are
`ready-for-human`: each needs a `/grill-with-docs` + `/to-spec` session first. 14 is `needs-info` until the superadmin
access model is decided.

2026-11-06 (maintainer): 14 decided as a time-boxed, audited admin mode (no blanket override), now `ready-for-human`.
18: built-in CI gets an Actions repo tab; the PR Checks tab stays the results view.

2026-11-06 (wave 1 re-score, ticket 22): real app, desktop, 1440 light and dark, at origin/main 7ce58dbb (tickets
01–08 and 23 merged), seeded throwaway server. Two independent reviewers with one brief: Claude (Sonnet 5.5, medium) and
Codex (GPT-6.1 Sol). Neither was told the baseline or the target.

| Dimension                | Baseline | Wave 1 target | Claude | Codex | Mean of both |
| ------------------------ | -------- | ------------- | ------ | ----- | ------------ |
| Visual design            | 7.9      | 8.6           | 8.0    | 8.0   | 8.0          |
| Information architecture | 7.75     | 7.75          | 8.25   | 7.5   | 7.88         |
| Interaction & feedback   | 6.0      | 7.5           | 7.75   | 7.0   | 7.38         |
| Empty / error / edge     | 6.2      | 7.1           | 7.5    | 7.0   | 7.25         |
| Accessibility            | 6.6      | 7.4           | 8.0    | 7.0   | 7.5          |
| Content & microcopy      | 6.85     | 8.2           | 8.0    | 7.0   | 7.5          |
| Dark mode                | 8.25     | 8.25          | 8.5    | 8.0   | 8.25         |
| Feature completeness     | 6.2      | 6.2           | 8.0    | 6.5   | 7.25         |
| **Overall**              | **7.0**  | **7.6**       | **8.00** | **7.25** | **7.63**  |

Wave 1 met its 7.6 target on the mean of both reviewers (Claude above it, Codex below). The reviewers disagree most on
Feature completeness (1.5 points) and Accessibility (1.0): Claude counted what exists, Codex counted what a forge user
expects (PR discovery, notification triage, editing workflows). Neither reviewer is near 9.5 on any dimension.

Limits of this pass:

- The harness cropped pages taller than 3200px to the viewport (a `clip` without `fullPage`), so 31 of the 75 light
  shots are 900px tall and the long ones (settings, org and account settings, admin users, audit log, projects) lost
  their lower parts. Codex also read the source for each page; Claude viewed 15 of the shots. Fixed for wave 2.
- Claude viewed about 15 of the 150 shots (mostly light) and sampled the rest by route; Codex viewed all of them. Findings
  Claude could not confirm are marked "(unverified)" in the tickets.
- The Codex reviewer did not run the app; interaction scores come from source reading.

Findings: 54 from Claude and 38 from Codex. Fixed in the polish PR: merge-ready subtitle claimed passed checks and
approvals it never checked; topic "Next" always shown; native controls stayed light in dark mode (`color-scheme`);
error toasts vanished in 4s with no dismiss; the wiki header offered Edit on a missing page; PR files diff headers were
mouse-only; the diff-load failure gave no next step; admin settings showed raw keys; the register form hid the
8-character rule; a filtered issue list said "No open issues" with no way back. Opened as tickets: 24–31. Left as
comments on running tickets: 10, 11, 12, 13, 14, 20.

2026-11-12 (wave 2 re-score, ticket 22): real app, desktop, 1440 light and dark, at origin/main df324147 plus the wave 1
polish (tickets 09–14 and 30 merged), seeded throwaway server. Same two reviewers and brief as wave 1: Claude (Sonnet
5.5, medium) and Codex (GPT-6.1 Sol), neither told the baseline, target or earlier scores.

| Dimension                | Baseline | After wave 1 (measured) | Wave 2 target | Claude   | Codex    | Mean of both |
| ------------------------ | -------- | ----------------------- | ------------- | -------- | -------- | ------------ |
| Visual design            | 7.9      | 8.0                     | 8.6           | 7.5      | 8.0      | 7.75         |
| Information architecture | 7.75     | 7.88                    | 8.75          | 7.0      | 8.0      | 7.5          |
| Interaction & feedback   | 6.0      | 7.38                    | 8.0           | 7.0      | 7.25     | 7.13         |
| Empty / error / edge     | 6.2      | 7.25                    | 7.9           | 7.0      | 7.0      | 7.0          |
| Accessibility            | 6.6      | 7.5                     | 8.4           | 6.5      | 7.25     | 6.88         |
| Content & microcopy      | 6.85     | 7.5                     | 8.2           | 7.0      | 8.0      | 7.5          |
| Dark mode                | 8.25     | 8.25                    | 8.25          | 8.5      | 8.0      | 8.25         |
| Feature completeness     | 6.2      | 7.25                    | 7.6           | 7.5      | 7.25     | 7.38         |
| **Overall**              | **7.0**  | **7.63**                | **8.2**       | **7.25** | **7.59** | **7.42**     |

Wave 2 did **not** reach its 8.2 target, and the mean is 0.21 below wave 1's 7.63. Only Feature completeness rose
(7.25 to 7.38); Content and Dark mode held; Visual, IA, Interaction, Edge and Accessibility fell. The two passes are not
like for like: wave 1 sampled about 15 of 150 shots (Claude) and Codex read source, while this pass has full-page shots
of 124 states per theme and both reviewers viewed all 290 slices, including the new wave 2 states. A stricter, fuller
look explains some of the drop, but the pass cannot separate that from real regressions. Claude scored lower than Codex
on every dimension except Edge (equal), Dark mode and Features; Visual, IA and Content differ by a full point.

Harness notes for wave 3:

- The brief wrongly said admin pages are refused outside admin mode. `/admin/users` and the other instance pages are
  superadmin-only and not gated by admin mode (`docs/access-control.md`), so both reviewers' "renders without refusal"
  finding on `admin-forbidden` is a brief error, not a bug. Say instead that repository and organization pages are
  gated.
- The merge-strategy menu shot (`117`) never opened: the harness selected on text and the trigger is an icon with
  `aria-label="Choose merge strategy"`. Both reviewers flagged it as unverified; opened and checked in the polish PR.
  A full-page shot also clips a modal overlay to the first viewport, so modal states are viewport shots (fixed).
- The harness probed `sort:comments-desc` and `sort:updated-desc`, which are not valid sort values (`newest`, `oldest`,
  `updated`, `comments`). Both reviewers reported the empty list as a bug; the real defect underneath was that nothing
  told the user the token was searched as text (fixed).
- The account lists (`/issues`, `/pulls`) take `filter`/`state`/`sort`, not `q`, so the probed URLs showed an unfiltered
  list: a real inconsistency, ticket 38.
- Claude's first reads of many images returned "request limit"; it re-read them (notes file) and listed the shots whose
  valid view came last. Treat its per-shot claims as seen.

Findings: 35 from Claude and 22 from Codex. Fixed in the polish PR: a known qualifier with a bad value (`sort:comments-desc`)
searched as text with no explanation (unknown keys such as `bogus:value` stay silent: `std::vector` and `12:30` are
ordinary text); "Clear filters" shown twice in an empty list; code search showed
literal `**` around matches (now `<mark>`); org settings said "Teams aren't wired up yet" and showed disabled buttons;
the release form placeholder named a roadmap phase; the merge box listed only the conflicts when changes were also
requested. Opened as tickets: 32–40. Added as comments on open tickets: 24, 25, 27, 28, 29, 31. Not bugs: the admin
users page outside admin mode and the empty merge-strategy menu (harness), and the sort-zeroes-list report (invalid
sort value, see above).

2026-11-12 (triage): 32, 33, 35–40 `ready-for-agent`; 34 `ready-for-human` (teams needs a spec). 36 waits for 31
(project-row Delete moved from 31), 37 for 32 (pull pages), 25 for 24 (`home.templ`). Order: the polish tickets update the hand mocks in
their own PRs.

2026-11-12 (maintainer): ticket 21 is `wontfix`; mocks stay design-first and hand-written. See
[`../2026-11-12-mockups-design-first/spec.md`](../2026-11-12-mockups-design-first/spec.md).

2026-12-11 (wave 3 re-score, ticket 22): real app, desktop, 1440 light and dark, at origin/main 09a7a92e (tickets 15–19,
27, 34 and the wave 2 polish merged), seeded throwaway server. Same brief as wave 2, extended to the states shipped
since: CI runs, packages, release assets, secret alerts and a blocked web commit, teams, edit preview, the command
palette and create menu, admin access policies and runners. 135 states per theme, 153 slices; both reviewers viewed all
306. Claude (Sonnet 5.5, medium) and Codex (GPT-6.1 Sol, high), neither told the baseline, target or earlier scores.

| Dimension                | Baseline | Wave 1   | Wave 2   | Target | Claude    | Codex     | Mean of both |
| ------------------------ | -------- | -------- | -------- | ------ | --------- | --------- | ------------ |
| Visual design            | 7.9      | 8.0      | 7.75     | 9.5    | 8.0       | 8.75      | 8.38         |
| Information architecture | 7.75     | 7.88     | 7.5      | 9.5    | 7.75      | 8.5       | 8.13         |
| Interaction & feedback   | 6.0      | 7.38     | 7.13     | 9.5    | 7.75      | 8.5       | 8.13         |
| Empty / error / edge     | 6.2      | 7.25     | 7.0      | 9.5    | 7.75      | 8.5       | 8.13         |
| Accessibility            | 6.6      | 7.5      | 6.88     | 9.5    | 7.25      | 8.25      | 7.75         |
| Content & microcopy      | 6.85     | 7.5      | 7.5      | 9.5    | 8.0       | 8.5       | 8.25         |
| Dark mode                | 8.25     | 8.25     | 8.25     | 9.5    | 8.75      | 8.75      | 8.75         |
| Feature completeness     | 6.2      | 7.25     | 7.38     | 9.5    | 7.75      | 8.5       | 8.13         |
| **Overall**              | **7.0**  | **7.63** | **7.42** | **9.5** | **7.88** | **8.53**  | **8.20**     |

Wave 3 rose 0.78 over wave 2, and every dimension rose, but it did **not** reach 9.5: no dimension got 9.5 from either
reviewer. Accessibility is lowest (7.75), Dark mode highest (8.75). Claude scored lower than Codex on every dimension
except Dark mode (equal). Claude's 32 findings lean to missing workflows and navigation; Codex's 14 lean to workflow
parity and labels.

Harness notes:

- The data the seed lacks was added over the API before capture: a team with a member and a repository grant, a
  generic package, a release with an asset, a registered `cz-runner` running a three-job workflow, and two secret
  alerts (one from a low-confidence key that was let through, one blocked web commit). An organization webhook was not
  created (the form wants the confirmation fields), so org settings show its empty state.
- No PR in the seed has a standing "changes requested" review, and the admin cannot post one on another user's repo,
  so `pull-changes-requested` shows a ready PR; the changes-requested box appears on `pull-owner-open`.
- `command-palette` was a full-page shot, so the overlay covers only the first viewport. Its empty list is real, not a
  timing artefact: repository suggestions match the name's start only (ticket 47).
- The first capture hit a 500 on `/siteadmin/bright-harbor/pulls` (fixed, below).

Fixed in the polish PR: the repository pull request list returned 500 for any repository with a reviewed pull request
(`ListByPullIDs` selected 10 columns for a 13-column scan); a web commit blocked by push protection showed git's raw
status line (now a titled alert naming the secret type, file and line, with a link to the alert); secret-alert
notifications showed the raw type id (`generic_api_key`); notification times wrapped to two lines; the identity dialog
said "This change needs your password" when entering admin mode. Opened as tickets: 41–50. Not a bug: the
`sort:comments-desc` warning (the harness probes an invalid sort value on purpose). Reopened for triage in 47: wave 2's
decision to keep unknown qualifier keys silent, which both reviewers flagged again.

2026-12-12 (wave 4 re-score, ticket 22): real app, desktop, 1440 light and dark, at origin/main b35364d4 (tickets 41–50,
#354–#357 and the next-steps streams #367–#371 merged), seeded throwaway server. Same brief as wave 3, extended to the
states shipped since: bulk selection, the account Author menu, out-of-range pages, @mention suggestions and the
saved-reply picker, the compare preview, a fork with Sync, an empty repository, the Files tab's Wrap lines, an invalid
unsubscribe link, the tokens section and a keyboard-focused Star. 148 states per theme, 170 slices; both reviewers
viewed all 340. Claude (Sonnet 5.5, medium) and Codex (GPT-6.1 Sol, high), neither told the baseline, target or
earlier scores.

| Dimension                | Baseline | Wave 1   | Wave 2   | Wave 3   | Target  | Claude   | Codex    | Mean of both |
| ------------------------ | -------- | -------- | -------- | -------- | ------- | -------- | -------- | ------------ |
| Visual design            | 7.9      | 8.0      | 7.75     | 8.38     | 9.5     | 8.5      | 9.0      | 8.75         |
| Information architecture | 7.75     | 7.88     | 7.5      | 8.13     | 9.5     | 8.25     | 9.0      | 8.63         |
| Interaction & feedback   | 6.0      | 7.38     | 7.13     | 8.13     | 9.5     | 8.25     | 9.0      | 8.63         |
| Empty / error / edge     | 6.2      | 7.25     | 7.0      | 8.13     | 9.5     | 8.5      | 9.0      | 8.75         |
| Accessibility            | 6.6      | 7.5      | 6.88     | 7.75     | 9.5     | 7.75     | 8.75     | 8.25         |
| Content & microcopy      | 6.85     | 7.5      | 7.5      | 8.25     | 9.5     | 8.5      | 8.75     | 8.63         |
| Dark mode                | 8.25     | 8.25     | 8.25     | 8.75     | 9.5     | 9.0      | 9.0      | 9.0          |
| Feature completeness     | 6.2      | 7.25     | 7.38     | 8.13     | 9.5     | 8.5      | 9.0      | 8.75         |
| **Overall**              | **7.0**  | **7.63** | **7.42** | **8.20** | **9.5** | **8.41** | **8.94** | **8.67**     |

Wave 4 rose 0.47 over wave 3 and every dimension rose or held, but it did **not** reach 9.5: no dimension got 9.5 from
either reviewer. Accessibility is still lowest (8.25), Dark mode highest (9.0). Claude scored lower than Codex on every
dimension except Dark mode (equal). Claude's 30 findings lean to visual consistency and edge states; Codex's 12 to
contradictory copy and missing recovery paths.

Keyboard focus after a swap (ticket 26's check), measured in a real browser: Enter on Star, Watch, an issue's Pin and
Lock (twice each, so both directions) leaves focus on the new control, and Revoke, after its confirm dialog, on
`#tokens-heading`. None lands on `<body>`. Both reviewers then flagged the ring itself: in the Star | count group only a
2px sliver of it showed (fixed, below).

The two deliberate trade-offs from ticket 47, judged: neither reviewer objected to showing the last page with a notice,
though Claude found it missing on the account pull request list (a bug, fixed below) and small elsewhere. Claude called
the page-only Author menu acceptable but invisible, so the menu now says so (below). Codex raised neither.

Harness notes:

- The seed generator changed since wave 3: the same flags build a different world, so the harness was remapped to
  equivalent states (`siteadmin/plain-widget` for the busy owner repo, `uma-varga/plain-forge#1` for changes requested,
  which another seeded user's review now gives). The data the seed lacks was added over the API as in wave 3, plus a
  fork, an empty repository and two tokens.
- Light and dark were first captured in parallel: the identity dialog's lockout from the two wrong-password states made
  admin mode fail in one theme. Capture the themes one after the other.
- The focus check toggles Star, so the activity feeds show repeated "starred" rows; Claude's grouping finding (ticket
  57) stands, but the sample is the harness's.
- `review-dialog-files` showed no dialog: the Files tab's review entry is a split button the harness didn't open
  (Claude flagged it unverified). `account-pulls-out-of-range` showed page 1 with no notice: a real bug (fixed, below).
- Claude's report that the invalid `sort:` warning doesn't list valid values does not reproduce: it does.

Fixed in the polish PR: the saved-reply picker was clipped by the editor toolbar's horizontal scroll; the focus ring in
segmented groups (Star | count, Unified | Split) showed as a sliver; the merged purple and Python/Ruby gist chips were
about 2.3:1 in light; the repository header named an older commit than the branch head when commits share a second;
a refused web edit's secret alert said the key stays in history; `/pulls?page=N` without a query lost the page on its
redirect, so the out-of-range notice never showed; home's "Repositories 14" against the subnav's 21 (now "14 owned");
the stray "Packages 195.3 KiB" line (now "Package storage: … used"); the dark heatmap's first step at about 1.5:1; no
month labels on the profile and repository calendars; repository home dates wrapping; the milestone breadcrumb's
missing space and lowercase pills; a reader's release saying "No files attached." under its source archives; the
register form showing hint and error for one rule; Title Case SSO buttons; the Read tab's "mark as done". Opened as
tickets: 53–61.

2026-12-13 (wave 5 re-score, ticket 22): real app, desktop, 1440 light and dark, at origin/main 5fd34b62 (tickets 53–62,
#375, and the wave 4 polish #374 merged), seeded throwaway server. Same brief as wave 4, extended to the states shipped
since: an empty comparison on the new pull request form, state cards on merged pull requests (one the signed-in user
merged in their own repository, `pull-merged-owner`), conflicting paths, the bulk Label and Assignee menus, the
secret alerts' Blocked pushes tab with the Allow… menu and its confirm dialog, the code editor on the new-file page,
and the admin recovery-contact warning. 156 states per theme, 177 slices; both reviewers viewed all 354. Claude
(Sonnet 5.5, medium) and Codex (GPT-6.1 Sol, high), neither told the baseline, target or earlier scores.

| Dimension                | Baseline | Wave 1   | Wave 2   | Wave 3   | Wave 4   | Target  | Claude   | Codex    | Mean of both |
| ------------------------ | -------- | -------- | -------- | -------- | -------- | ------- | -------- | -------- | ------------ |
| Visual design            | 7.9      | 8.0      | 7.75     | 8.38     | 8.75     | 9.5     | 8.5      | 9.25     | 8.88         |
| Information architecture | 7.75     | 7.88     | 7.5      | 8.13     | 8.63     | 9.5     | 8.25     | 9.0      | 8.63         |
| Interaction & feedback   | 6.0      | 7.38     | 7.13     | 8.13     | 8.63     | 9.5     | 8.5      | 9.0      | 8.75         |
| Empty / error / edge     | 6.2      | 7.25     | 7.0      | 8.13     | 8.75     | 9.5     | 8.5      | 8.75     | 8.63         |
| Accessibility            | 6.6      | 7.5      | 6.88     | 7.75     | 8.25     | 9.5     | 7.75     | 8.75     | 8.25         |
| Content & microcopy      | 6.85     | 7.5      | 7.5      | 8.25     | 8.63     | 9.5     | 8.5      | 9.0      | 8.75         |
| Dark mode                | 8.25     | 8.25     | 8.25     | 8.75     | 9.0      | 9.5     | 9.0      | 9.0      | 9.0          |
| Feature completeness     | 6.2      | 7.25     | 7.38     | 8.13     | 8.75     | 9.5     | 8.5      | 9.0      | 8.75         |
| **Overall**              | **7.0**  | **7.63** | **7.42** | **8.20** | **8.67** | **9.5** | **8.44** | **8.97** | **8.70**     |

Wave 5 moved the mean only 0.03 over wave 4, and did **not** reach 9.5: no dimension got 9.5 from either reviewer.
Visual design rose most (8.88; Codex 9.25, the first dimension score above 9 in any wave). Edge states
fell 0.12 and Accessibility held at 8.25, still lowest. Claude scored lower than Codex on every dimension except Dark
mode (equal). Claude's 24 findings lean to consistency and admin gaps; Codex's 10 to the merge box and copy that
contradicts the instance. Keyboard focus after a swap passed again (Star, Watch, Pin, Lock and Revoke).

Harness notes:

- The first capture was thrown away: the server binary embedded a stale `static/main.css` (Nov 5), because the file is
  gitignored and a plain `go build` doesn't regenerate it. Both reviewers scored that stylesheet (Claude 8.13, Codex
  8.59), with findings that were stale CSS (an unstyled "Confirm merge", white native checkboxes in dark, the code
  search highlight). Build with `make download-mermaid download-htmx build-css` first and check the served stylesheet.
- The seed world changed again: remapped to `siteadmin/frosty-sentry` for the busy owner repo. The merged and closed
  pull requests are seeded ones in another user's repository, merged without a recorded merge commit, so a reader sees
  only the state line; `pull-merged-owner` shows the full card. The seed now records merges the way the app does.
- Not bugs: the `sort:comments-desc` and `sort:updated-desc` warnings (the harness URLs use values the app never writes;
  the Sort menu writes `comments` and `updated`); "17:05 GMT+1" on replies (ticket 54 shows time of day in the viewer's
  zone); the dd.mm.yyyy milestone date picker (the browser's native control follows the OS locale); `127.0.0.1` in
  clone and install URLs (the harness base URL); the forgot-password page naming the admin when no contact is set
  (ticket 59 kept that fallback on purpose).
- Harness gaps Claude flagged: `review-dialog-files` again shows no dialog (the Files tab's review entry is a split
  button the harness doesn't open); `issue-new-saved-replies` shows the restored-draft notice from the previous
  mention state instead of the picker; `issue-new-mention` typed "@ama", so no org or team suggestions appear.

Opened as tickets: 63–70. A browser conflict resolver (Codex, unverified) is a feature, not polish, and has no ticket.

2026-12-14 (wave 6 polish): tickets 63–70 done in `fix/uiux-polish-wave-6`, a commit per ticket plus one review-fix
commit. Checked on the wave 5 harness at 1440 in light and dark. The local axe gate is green (169 passed, axe and keyboard specs); it had been red
on `main` too, because the bell's name carried the exact unread count while its badge showed "99+", and because the
allowlist keyed on seed-specific selectors. The last two allowlisted findings (the kanban
`<li role="button">` and the diff file header's nested controls) were fixed too, so the allowlist is empty. Left open:
search depth (ticket 70 item 3) needs its own spec. Next: the wave 6 re-score
(ticket 22).

2026-12-14 (wave 6 re-score, ticket 22): real app, desktop, 1440 light and dark, at origin/main f7f729a2 (tickets 63–70,
#377, merged), seeded throwaway server. Same brief as wave 5, extended to the states wave 6 changed: the merge box's
behind and unresolved-threads rows, a draft with conflicts on Conversation and Files, the bulk menus in a 1440x520
window (`issues-bulk-*-flip-viewport`), the issue title's Edit opening both editors (`issue-edit-open`), the conflict
box's copy button after a press (`pull-conflicts-copied-viewport`), audit log filters (`admin-audit-log-filtered`,
`admin-audit-log-filter-empty`), the Packages settings sections (`settings-packages`, `org-settings-packages`), the
blocked secret alert's badge and folded activity, a `Gemfile` with a development/test group, and Cancelled and Skipped
on Actions. 164 states per theme, 187 slices; both reviewers viewed all of them. Claude (Sonnet 5.5, medium) and Codex
(GPT-6.1 Sol, high), neither told the baseline, target or earlier scores.

| Dimension                | Baseline | Wave 1   | Wave 2   | Wave 3   | Wave 4   | Wave 5   | Target  | Claude   | Codex    | Mean of both |
| ------------------------ | -------- | -------- | -------- | -------- | -------- | -------- | ------- | -------- | -------- | ------------ |
| Visual design            | 7.9      | 8.0      | 7.75     | 8.38     | 8.75     | 8.88     | 9.5     | 8.75     | 9.25     | 9.0          |
| Information architecture | 7.75     | 7.88     | 7.5      | 8.13     | 8.63     | 8.63     | 9.5     | 8.5      | 9.25     | 8.88         |
| Interaction & feedback   | 6.0      | 7.38     | 7.13     | 8.13     | 8.63     | 8.75     | 9.5     | 8.75     | 9.0      | 8.88         |
| Empty / error / edge     | 6.2      | 7.25     | 7.0      | 8.13     | 8.75     | 8.63     | 9.5     | 8.75     | 9.0      | 8.88         |
| Accessibility            | 6.6      | 7.5      | 6.88     | 7.75     | 8.25     | 8.25     | 9.5     | 8.0      | 9.0      | 8.5          |
| Content & microcopy      | 6.85     | 7.5      | 7.5      | 8.25     | 8.63     | 8.75     | 9.5     | 8.5      | 9.25     | 8.88         |
| Dark mode                | 8.25     | 8.25     | 8.25     | 8.75     | 9.0      | 9.0      | 9.5     | 9.0      | 9.25     | 9.13         |
| Feature completeness     | 6.2      | 7.25     | 7.38     | 8.13     | 8.75     | 8.75     | 9.5     | 8.75     | 9.25     | 9.0          |
| **Overall**              | **7.0**  | **7.63** | **7.42** | **8.20** | **8.67** | **8.70** | **9.5** | **8.63** | **9.16** | **8.89**     |

Wave 6 moved the mean 0.19 over wave 5, the largest gain since wave 4, and did **not** reach 9.5: no dimension got 9.5
from either reviewer. Every dimension rose; Edge states recovered (+0.25) and Accessibility moved for the first
time since wave 4 (+0.25), though it is still lowest. Codex scored five dimensions at 9.25; Claude's lowest is
Accessibility at 8.0. Claude's 26 findings lean to destructive styling, form control consistency and small list pages;
Codex's 10 to the merge box's advisory rows, the issue edit's two Save buttons and the run page's icon-only job status.
Keyboard focus after a swap passed again (Star, Watch, Pin, Lock and Revoke).

Harness notes:

- Reused the wave 5 database (`czui-pg-w5`, migrated to 164; wave 6 adds no migrations) and a copy of its repositories
  and storage, rather than reseeding. Two edits for the new states: run 3's `deploy` job set to `skipped` (it was
  `success` after a failed `lint`), and `frosty-sentry`'s `Gemfile` rewritten through the web editor with a
  development/test group. The focus check's Revoke step found no tokens left after earlier waves, so two were created
  first and `settings-tokens` was re-shot.
- Built with `make download-mermaid download-htmx build-css` before `go build`; the served `main.css` (110,004 bytes)
  matched the fresh build.
- Shots ending `-viewport` are viewport shots: the bulk menus in a short window, and the conflict box scrolled into view
  right after its copy button was pressed.
- Not bugs: the Inbox and Unread counts match only because the seed has no read-but-kept notifications (Inbox shows its
  own count when they differ, `notifications.templ:399`); the admin pages are linked from the user menu
  (`layout.templ:241`), which no shot opens; the email on the profile shows only on your own profile
  (`user.templ:44`); a failed run in the list has no word beside its red cross on purpose (ticket 65 added words only
  for the hard-to-tell cancelled and skipped icons); commit history's pager has no total on purpose (counting a git
  walk is expensive); the forgot-password fallback naming the admin (ticket 59, as in wave 5); the
  `sort:comments-desc` warning and the empty search box on `?q=is:open` (harness URLs; the app writes `sort:comments`
  and shows `is:open` as the Open toggle); the saved-reply button has a name ("Insert a saved reply").
- Not polish: a browser conflict resolver (Codex, again), dependency advisories and more bulk actions (Claude), branch
  rows with author and ahead/behind counts (Claude), and grouping the twelve repository tabs (Codex) are feature or
  layout proposals with no ticket.
- Harness gaps Claude flagged, as in wave 5: `review-dialog-files` shows no dialog and `issue-new-saved-replies` shows
  the restored-draft notice instead of the picker.

Opened as tickets: 71–78, all `needs-triage`.

2026-12-14 (wave 7 polish): tickets 71–78 done in `fix/uiux-polish-wave-7`, rebased on main after #378 and #379, a commit
per ticket plus one test fix (the default-branch select's attribute order under `components.Select`). Ticket 77's reauth
wording applies on `confirmAction`, the path #379's identity dialog uses; the redirect-style settings forms keep the
generic `reauth_failed` text. `TestPageSettings_OffersConnectWithReauthentication` fails on main since #379 as well, so
this branch doesn't touch it.

2026-12-14 (wave 7 re-score, ticket 22): real app, desktop, 1440 light and dark, scored at origin/main ef56630f (tickets
71–78, #380, squash-merged; the capture ran on the identical tree at 899434fd), seeded throwaway server. The wave 6
scripts had been cleared from `/tmp`, so the harness was rebuilt from `tests/a11y` (`routes.js` and the fixture
discovery in `global-setup.js`) plus a new capture script: 128 states per theme (the 81 listed routes, 47 interaction
and data states), not wave 6's 164. Neither reviewer was told the baseline, target or earlier scores. Codex (GPT-6.1 Sol,
high) viewed all 128 states in both themes. Claude (Sonnet 5.5, medium) skipped 24 states and one theme of 28 more in its
first pass, so a second Claude run opened those and finalised the scores; its two reviews together cover all 256 shots.

| Dimension                | Baseline | Wave 1   | Wave 2   | Wave 3   | Wave 4   | Wave 5   | Wave 6   | Target  | Claude   | Codex    | Mean of both |
| ------------------------ | -------- | -------- | -------- | -------- | -------- | -------- | -------- | ------- | -------- | -------- | ------------ |
| Visual design            | 7.9      | 8.0      | 7.75     | 8.38     | 8.75     | 8.88     | 9.0      | 9.5     | 8.5      | 8.75     | 8.63         |
| Information architecture | 7.75     | 7.88     | 7.5      | 8.13     | 8.63     | 8.63     | 8.88     | 9.5     | 8.0      | 8.5      | 8.25         |
| Interaction & feedback   | 6.0      | 7.38     | 7.13     | 8.13     | 8.63     | 8.75     | 8.88     | 9.5     | 8.0      | 8.25     | 8.13         |
| Empty / error / edge     | 6.2      | 7.25     | 7.0      | 8.13     | 8.75     | 8.63     | 8.88     | 9.5     | 8.0      | 8.5      | 8.25         |
| Accessibility            | 6.6      | 7.5      | 6.88     | 7.75     | 8.25     | 8.25     | 8.5      | 9.5     | 7.5      | 8.25     | 7.88         |
| Content & microcopy      | 6.85     | 7.5      | 7.5      | 8.25     | 8.63     | 8.75     | 8.88     | 9.5     | 8.0      | 8.5      | 8.25         |
| Dark mode                | 8.25     | 8.25     | 8.25     | 8.75     | 9.0      | 9.0      | 9.13     | 9.5     | 8.5      | 8.75     | 8.63         |
| Feature completeness     | 6.2      | 7.25     | 7.38     | 8.13     | 8.75     | 8.75     | 9.0      | 9.5     | 8.5      | 8.5      | 8.5          |
| **Overall**              | **7.0**  | **7.63** | **7.42** | **8.20** | **8.67** | **8.70** | **8.89** | **9.5** | **8.13** | **8.50** | **8.31**     |

Wave 7 scored **0.58 below wave 6** on the mean (Claude -0.50, Codex -0.66), and no dimension reached 9.5. This is not
evidence that tickets 71–78 made the app worse; two things changed besides the code. First, the state set is different
and smaller, so the scored surface is not the wave 6 one. Second, both reviewers (new sessions, as every wave) weighted
small secondary text, icon-only controls, cross-screen count consistency and "does this screen finish its job" more
heavily, which accounts for Accessibility (7.88) and Information architecture (8.25) being lowest. The tickets' own
states were confirmed working in the shots: the merge box's muted note rows and red conflict icon, the unresolved-threads
link landing on the thread (a 2px outline on it), Skipped and Cancelled words on the run page, the issue edit form's one
Save, the admin mode page's one-hour length and the password-only reauth message, the Close buttons as outlines. Compare
waves with care: a like-for-like wave 8 re-score should reuse this wave's capture script.

Findings: Claude 30 plus 20 more in its second run, Codex 75. Many are the same issue seen by both (title error placed at
the foot of the form, run page job detail, copy confirmation, form markers, project cards, closed-state icons, the
admin area's identity). The ones with the largest score cost: the issue edit error away from its field (both), the run
page's empty job detail and truncated names (both), counts that disagree between screens (Claude), small text and
icon-only controls (both), and the pull request page repeating each fact (both).

Harness notes:

- A new database `czui7` in a throwaway container `czui-pg-w7` (port 5617), migrated to 164 and seeded with
  `cz-admin seed --users 12 --orgs 2 --repos 10`; `czui` in `czui-pg-w5` was not touched. Extra data on the throwaway
  instance: run 1's jobs set to success, failure, skipped, and a cancelled job with a 52-character name; a release body
  with `##`, `###` and `#` headings; three unversioned and one versioned Bundler dependencies on sturdy-quill; a pull
  request behind its base, one with conflicts and a draft with conflicts (branches pushed into the bare repository and
  opened through the API); a team named Core. Wave 6's `Gemfile` through the editor, its two tokens and its audit rows
  were not recreated.
- Built with `make download-mermaid download-htmx build-css build-cli build-backend` first (Tailwind v4.3.4 downloaded to
  `bin/`); the served `main.css` was 110,233 bytes, the same as the fresh build.
- Capture ran light then dark, never together. The server died once mid-capture when started as a background task; later
  runs started it and the capture script in one foreground call.
- Evidence (not committed; `/tmp` may be cleared): capture script, extras and reviewer files under
  `/private/tmp/claude-501/-Users-mk--t3-worktrees-cloudzilla-app-tech-uiux-rescore-wave--a46f41aa1009d573/7499a860-f570-4d83-9748-8077dbd809fe/scratchpad/`
  (`h/capture.js`, `h/extras.js`, `h/shots/{light,dark}/`, `review/BRIEF.md`, `review/codex.md`, `review/claude.md`,
  `review/claude-part2.md`).
- Not bugs: the Inbox and Unread counts, the admin pages being linked from the user menu, a failed run with no word in the
  list, commit history's pager without a total (all as in wave 6); the forgot-password fallback naming the admin was
  deliberate in ticket 59, but Codex and Claude both found it a dead end for a signed-out user, so ticket 90 asks for the
  contact to be shown when set.
- Harness gaps: `pull-files-review-menu` and `repo-settings-selects` show the closed control, not the opened menu;
  `repo-milestones-closed` shows the Open tab (`?state=closed` is not the closed filter); the topic pager's total was not
  exercised (one repository on the topic); secret scanning and the wave 6 bulk-menu flip, conflict-box viewport and `Gemfile`
  states were not captured. Ticket 84 (copy confirmation on commit rows) needs a quick look at the real button first:
  the capture has no clipboard permission, which may hide the tick.
- Not polish (no ticket): a browser conflict resolver and a CI log viewer (both reviewers; ticket 80 covers only the
  empty detail), pull request list readiness and filters, cross-fork compare, branch rows with ahead/behind and
  last activity, commit history filters and signature badges, project board filters, notification triage and
  per-row actions, a Follow button, a wiki revision history entry, and repository feature toggles.

Opened as tickets: 79–97, all `needs-triage`.

2026-12-14 (wave 9 re-score, ticket 22): real app at origin/main 1b30b181 (tickets 79–98), 1440 light and dark, 145
states per theme on wave 7's harness plus 17 states. One reviewer (Claude Opus 5.5) instead of two, so the 8.63 is not
a like-for-like trend point; the per-page table in [audit.md](./audit.md#wave-9-re-score-2026-12-14) scores wave 7's own
captures with the same reviewer for that. One regression (102, from ticket 81). Opened as tickets: 99–108, all
`ready-for-agent`, in four branches.

2026-12-15 (wave 9 post-merge review): #392–#395 merged before review, so each squash commit was reviewed read-only
against its tickets. Nothing important; the follow-ups became tickets 109–117, merged as #397–#400. Ticket 117's
benchmark showed a 100k-commit directory listing taking 134 s uncached, which opened ticket 118.

2026-12-15 (wave 10 re-score, ticket 22): real app at origin/main 6ef1050e (tickets 99–118), 1440 light and dark, 161
states per theme on wave 7's harness with the wave 9 states re-added and 16 new ones. Two reviewers, as in waves 2–7:
Codex (GPT-6.1 Sol, high) and Claude (Sonnet 5.5, medium), the Claude one in four shards after a single run opened 9 of
161 states and was discarded. Mean **8.46** (Claude 8.38, Codex 8.53), against wave 7's 8.31 and wave 9's single-reviewer
8.63; no dimension at 9.5, Accessibility lowest (8.16). Every ticket from 99 to 118 holds except the account Pull
requests count of 107 (ticket 122), and ticket 98's keyboard pass, skipped in wave 9, passes. Codex's high finding (blank
action labels in dark) is not real. Opened as tickets: 119–137, all `ready-for-agent`, in six branches. Details,
feature gaps and harness notes in [audit.md](./audit.md#wave-10-re-score-2026-12-15).

2026-12-19 (wave 14 re-score, ticket 22): 8.35 at 6e11e609 (Claude 8.27, Codex 8.44), two reviewers over 245 states at
1440, 820 and 390 in both themes; no dimension at 9.5, Accessibility lowest (8.00). Down 0.13 from wave 13, tablet and
phone level at 8.04, after tickets 174–190 (#434–#437); much of the drop is a harness artefact (a pull request in the
enriched CI repository read "All checks have passed" above a failed run). Opened as tickets: 191–221, all
`ready-for-agent`, in five branches. Details, feature gaps and harness notes in
[audit.md](./audit.md#wave-14-re-score-2026-12-19).

2026-12-19 (wave 14 correction): the four pull request states were re-shot on a fixture whose checks agree and
re-scored by the same two reviewers. Corrected overall **8.41** (Claude 8.29, Codex 8.53), -0.07 from wave 13 instead
of -0.13; the pull request conversation moves from 7.97 to 8.53. Tickets 191–221 stand. Details in
[audit.md](./audit.md#corrected-scores).

2026-12-22 (wave 15 re-score, ticket 22): **8.63** at 0c6768c3 (Claude 8.41, Codex 8.84), two reviewers over 274 states
at 1440, 820 and 390 in both themes; no dimension at 9.5, Accessibility lowest (8.16). Up 0.22 from wave 14's corrected
8.41, tablet and phone up 0.34 to 8.38, after tickets 191–221 (#439, #441–#444); more than half of the gain is the Codex
run. Opened as tickets: 222–257, all `ready-for-agent`, in five branches. Details, feature gaps and harness notes in
[audit.md](./audit.md#wave-15-re-score-2026-12-22).
