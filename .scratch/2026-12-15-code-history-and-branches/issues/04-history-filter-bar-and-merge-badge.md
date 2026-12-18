# 04: Filter bar and merge markers on commit history

Created: 2026-12-15
Category: enhancement
Status: done
Blocked by: 03

Spec: [../spec.md](../spec.md) (History). Mock: [commits.html](../../../mockups/commits.html)
(`#q=author:daisy+since:2026-05-01`, `#state=empty|truncated|merges`).

## What to build

- `components.HistoryFilterBar` in `internal/view/components/history_filter.templ`: a search field (free text and
  qualifiers), an Author popover (a text input), a Date popover (two `<input type="date">`), a Merges menu (All commits,
  Hide merges, Only merges), removable chips, "N commits" and Clear filters. Each control is a GET form carrying the other
  filters as the one `q`, so it works without JavaScript. It reuses the `ListFilterChip` and `ListFilterData` types
  read-only; do not edit `list_filter.templ` (list-filtering-and-triage is editing it).
- `PageCommits`: parse `q` with `commitquery`; with no filter keep `GetCommits`, with one call `FilterCommits`. Pass the
  bad tokens as notices. The pager keeps `q`. A "No commits match these filters." state with Clear filters; a truncated
  result says "Searched the latest 10,000 commits. Narrow the dates or pick another branch." (the real figure).
- Merge markers: a row with two or more parents gets a `Merge` badge before the SHA with a tooltip "Merged <short second
  parent>" and the second parent linked from the meta line. Shown with and without a filter.
- Update `mockups/commits.html` (a merge row, the bar, the empty and truncated states, `#q=` to open filtered) and
  `mockups/COVERAGE.md`; the "Commit history" section of `docs/code-browser.md` (query keys, date meaning, scan budget).

## Acceptance criteria

- [x] `author:`, `since:`, `until:`, `merges:` and free text filter as the parser and service define; the URL holds the
      whole state and back/forward restore it
- [x] The page works with JavaScript off; popovers close on Escape and outside click and have labelled fields
- [x] A merge commit shows the badge and its second parent; a root commit and an ordinary commit show neither
- [x] An empty result and a truncated result each say why; neither shows an empty list silently
- [x] The ref badge, Browse code, CI and signature badges, copy and browse buttons are unchanged
- [x] A private repository is 404 to anonymous; filters leak nothing the unfiltered page doesn't
- [x] Real page checked at 1440 in light and dark on a throwaway server, with the mock beside it

## Comments

2026-12-15 (implementation): `components.HistoryFilterBar` takes a `HistoryFilterData` that embeds `ListFilterData` and
uses `ListFilterChip` unchanged; `list_filter.templ` is untouched. The search field edits the whole `q`; the Author,
Date and Merges forms send the rest of the query as `q` plus `author`, `since`/`until` or `merges`, and `PageCommits`
folds them into one canonical `?q=` with a 303 (`redirectHistoryForm`), after the read check, so a private repository
stays a 404 to anonymous callers whatever the parameters. The Merges radios submit on change with JavaScript and show an
Apply button without it. Popovers close on Escape (focus returns to the summary) and on an outside click (Alpine).

The count reads "N commits", or "N+ commits" when a later page has more or the scan stopped short; paging counts
matches, so it can't give a total without scanning everything. A truncated search with no matches says "0 commits" plus
the "Searched the latest 10,000 commits" note and the empty state. The Merge badge's tooltip is "Merged <short>" as
the ticket says; the mock's "into this branch" was dropped, since the ref can be a tag or a SHA. The mock's bad-token
notice now uses the app's wording. `components.Thousands` replaces the two private copies in `pages` and `fragments`.

Live check: a throwaway server on :18243 with a scratch DB, a 220-commit demo repository with two merges and three
authors, and the 100k-commit benchmark history, at 1440 in light and dark beside the mock: filter bar, Date popover,
chips, Merge rows, the bad-token notice, the empty and truncated states, and the Merges menu with JavaScript off. Author
→ Merges → Date applied in turn built `author:daisy since:2026-12-01 merges:hide lockfile`; back and forward restored
each step, and a chip removed its qualifier. On the 100k history over HTTP: unfiltered 68 ms, a month at the tip 71 ms,
`author:rare` 441 ms, a month 50k back 507 ms and a message matching nothing 549 ms (the last three truncated).
