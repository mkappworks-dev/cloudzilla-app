# Comment timestamps, "−0" counts and a release heading that outranks its siblings

Created: 2026-12-14
Category: enhancement
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-9-forms-and-content` | `.worktrees/fix+wave-9-forms-and-content` | — | polish (wave 9 findings) | S | Content +0.1, Visual +0.05 |

## Problem

1. Discussion replies are stamped "Dec 14, 2026 17:57 GMT+1" while the opening post, issue comments and pull request
   comments show "Dec 14, 2026" (`discussion`). Pull request commits read "committed Dec 2, 2026" while the repository's
   commit list reads "committed at 02:41 GMT+1" under a day heading (`pull-commits`, `repo-commits`). Ticket 83 set one
   format for lists; these two are the remaining exceptions.
2. Ticket 88 hid "−0" in pull request summaries and file headers. The commit page still says "1 file changed, +7 −0"
   and the Contributors table "+68 −0" (`commit`, `contributors`).
3. A release body's `# Upgrade notes` renders as a large h1 on the release page, bigger than its `## Changes` above it,
   while the releases list scales the same body down evenly (`release`, `release-notes-crop`, `releases`).

## Scope

- Discussion replies use the same timestamp component as issue comments (date, with the exact time in the tooltip).
- Pull request commits group by day and show the time like the repository commit list, or both show dates; one rule.
- Hide a zero side of +/− on the commit page and Contributors, as ticket 88 did for pull requests.
- On the release page, shift Markdown headings so a body `#` renders no larger than the page's section headings, as the
  list does.

## Acceptance criteria

- [x] Every comment and commit row in the scored states uses the shared format
- [x] No "−0" or "+0" in the commit page summary and the Contributors table
- [x] Release body headings keep their relative order of size, all below the page title
- [x] `discussion_detail.html`, `pr_commits.html`, `commit.html`, `contributors.html` and `release_detail.html` in
      `mockups/` follow, checked at 1440 in light and dark

## Verification

Seeded throwaway server: the discussion, a pull request's Commits tab, a commit, Contributors and the `v1.0.0` release
with the wave 9 body (`##`, `###` and `#` headings), both themes.

## Comments

2026-12-14 (wave 9 re-score): opened by ticket 22.

2026-12-14 (implemented): discussion replies use `timefmt.Date` with the exact time in the tooltip, like issue comments (the opening post gained the tooltip too). Pull request commits read "committed at <clock>" under their day heading, matching the repository commit list. The commit page summary and Contributors table hide a zero side of +/−. Release body headings on the release page (and its edit preview) are capped at 17/15/14px for h1/h2/h3 with their order kept, so a body `#` no longer outranks the page's section headings. The five mocks follow, checked at 1440 in light and dark.
