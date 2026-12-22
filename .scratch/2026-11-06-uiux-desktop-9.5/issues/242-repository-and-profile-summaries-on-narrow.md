# Repository and profile: summaries under long content at 820 and 390

Created: 2026-12-22
Category: enhancement
Status: done

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex findings 57 and 58; Claude shard 1 (3, 5 and 24) and
shard 6 (25). States `repo`, `profile`, `w11-profile-follow`, `w11-nojs-header`.

## Problem

At 820 and 390 releases, languages and contributors follow the whole README, and a profile's organizations and languages
follow its activity. At 390 the latest commit's author cuts to "sitead…" beside a full commit count.

## Scope

- A short summary or jump links above the README and the activity at 820 and 390
- The commit count moves to the branch row at 390

## Acceptance criteria

- [x] At 820 releases and languages are reachable from the first screen
- [x] At 390 the commit author reads in full
- [x] Mock and real match in both themes

## Comments

Claude (2026-12-22): below `lg` the repository home opens with a summary row (latest release, top three languages,
contributor count, a jump to About) above the branch row; at 390 the commit count moves into the branch row, so the
latest commit's author has the line to itself. The profile's sidebar (organizations, top languages) comes first below
`lg`, two columns at `md`. Organization avatars are untouched (256).
