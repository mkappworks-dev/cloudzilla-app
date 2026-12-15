# 04: Filter bar and merge markers on commit history

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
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

- [ ] `author:`, `since:`, `until:`, `merges:` and free text filter as the parser and service define; the URL holds the
      whole state and back/forward restore it
- [ ] The page works with JavaScript off; popovers close on Escape and outside click and have labelled fields
- [ ] A merge commit shows the badge and its second parent; a root commit and an ordinary commit show neither
- [ ] An empty result and a truncated result each say why; neither shows an empty list silently
- [ ] The ref badge, Browse code, CI and signature badges, copy and browse buttons are unchanged
- [ ] A private repository is 404 to anonymous; filters leak nothing the unfiltered page doesn't
- [ ] Real page checked at 1440 in light and dark on a throwaway server, with the mock beside it
