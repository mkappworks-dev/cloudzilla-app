# Milestones, releases, pagers and board cards

Created: 2026-12-14
Category: enhancement
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-7` | `.worktrees/fix+uiux-polish-wave-7` | — | polish (wave 6 findings) | M | Visual +0.1, IA +0.1, Content +0.1 |

## Problem

Smaller list and detail issues (wave 6):

1. Milestones are listed newest first (`ORDER BY m.created_at DESC`, `milestone_store.go:54`), not by due date, and
   each card says progress twice ("0 / 2 issues closed" and "0% complete · 0 closed · 2 open")
   (`repo-milestones`; Claude).
2. A release body's `h2` ("Changes") renders larger than the release's own title in the list (`repo-releases`;
   Claude).
3. Topic and activity pagers say "Page 1" without a total (`components.Pager(…, 0, …)` in `topic.templ:63` and
   `activity.templ:161`), though both pages know their counts (`topic`, `activity`; Claude). Commit history stays
   open-ended on purpose: counting a git walk is expensive.
4. A board card's description is cut to one line (`line-clamp-1`, `project_detail.templ:346`) (`project-detail`;
   Codex).
5. The repository commit list has no copy-SHA button; the pull request commit list does (`pr_commits.templ:74`)
   (`repo-commits`; Claude).
6. A dependency with no version shows an empty cell (`rubocop` in `repo-dependencies`; Claude).

Shot names refer to the wave 6 capture (spec.md, Comments, 2026-12-14).

## Scope

- Open milestones sort by due date (no due date last), and progress shows once.
- Headings inside release bodies are capped below the release title.
- Topic and activity pass their totals to the pager.
- Board card descriptions show up to three lines.
- Repository commit rows get the same copy-SHA button as pull request commits.
- An empty dependency version shows "—" with an accessible "any version".

## Acceptance criteria

- [x] Each item in Scope done
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 6 re-score): opened by ticket 22.

2026-12-14 (triage): ready-for-agent. Decisions:

1. Milestones: `ListByRepo` orders `CASE WHEN m.due_date IS NULL THEN 1 ELSE 0 END, m.due_date ASC, m.created_at DESC`, so
   due dates sort first, soonest first, no due date last; the open and closed split is made in the service/page from the
   same list, so closed milestones sort the same way. Progress shows once: drop the "N / M issues closed" label above the
   bar (`ProgressBar`'s own label) on the list card, keep the bar and the "X% complete · N closed · M open" line. Check
   other `ProgressBar` callers (milestone detail) before changing the component; if they rely on its label, add a
   `ProgressBarBare` variant.
2. Release body headings: cap in CSS on the release body container, not in the Markdown renderer: `[&_h1]:text-base
   [&_h2]:text-base [&_h3]:text-sm` etc. on the list's body wrapper so no heading beats the title's size (find the
   release title class in `releases.templ`).
3. Pagers: `components.Pager(page, totalPages, …)`. Topic: `totalPages = ceil(data.Total / pageSize)` (the handler's page
   size constant; export or pass it in `TopicData`). Activity: the total is `ScopeCounts[Filter]` over the feed's page
   size; if the feed size isn't a constant, add `TotalPages` to `ActivityData`. Commit history stays open-ended.
4. Board cards: `line-clamp-1` → `line-clamp-3` at `project_detail.templ:346`.
5. Repo commits: add `@components.CopyButton` for the SHA to each row of `commits.templ` the way `pr_commits.templ:74`
   does; the row's link is an `after:absolute` stretch link, so the button needs `relative z-10`. Check the id each
   button's `sourceID` points at is unique per row.
6. Dependencies: an empty version renders `—` with `<span class="sr-only">any version</span>` (`dependencies.templ`).
- Tests: milestone ordering (store integration test), pager total on topic and activity, dependency cell.
- Mocks: `milestones.html`, `releases.html`, `topic.html`, `activity.html`, `project.html`/`project_board.html`,
  `commits.html`, `dependencies.html`.

2026-12-14 (triage): all of 71–78 ship as one branch and one PR, `fix/uiux-polish-wave-7`, a commit per ticket in number order. `Blocked by` is that commit order.

2026-12-14 (implemented): (1) `MilestoneStore.ListByRepo` orders `(due_date IS NULL), due_date, created_at DESC`, so the soonest due date comes first and undated milestones come last. The list card draws a new `ProgressBarBare` and keeps the one "X% complete · N closed · M open" line; milestone detail keeps `ProgressBar`. (2) Release bodies in the list cap `h1`–`h3` at `text-base`, below the `text-lg` title. (3) Topic and activity pass `TotalPages` (a new `view.PageCount`; activity uses the scope count for the current filter and never claims fewer pages than `HasMore` implies), so they read "Page 1 of N". Commit history stays open-ended. (4) Board card descriptions use `line-clamp-3`. (5) Repository commit rows get the pull request list's copy-SHA button (`copySha`). (6) An empty dependency version shows "—" with a screen-reader "any version". Tests: a store integration test for milestone order, the dependency cell, `PageCount` and the activity pager. Mocks: `milestones.html`, `releases.html`, `topic.html`, `activity.html`, `project_board.html`, `commits.html`, `dependencies.html`. Checked on the real milestones, commits and activity pages and on the mocks at 1440 in light and dark.
