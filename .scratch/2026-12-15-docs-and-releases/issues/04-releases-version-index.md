# 04: Releases version index

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: —

Spec: [../spec.md](../spec.md)

## What to build

A "Versions" index for the releases list, per `mockups/releases.html`.

- At `lg` and up, a sticky aside at the left of the list (200 px, own scroll when taller than the viewport) with one row
  per release in list order: the tag in mono, a Latest, Pre-release or Draft marker, the publish date ("Not published"
  for a draft) and the release's total downloads when above 0 (`1,300 ↓`).
- Below `lg`, the same list in a closed `<details>` above the list, "Versions (N)".
- Each row links to `#rel-<release id>`; each card gets that `id` and `scroll-mt` clear of the header.
- `ReleaseView` gains `TotalDownloads` (sum of its files' `DownloadCount`), filled in `PageReleases` from the assets it
  already loads. The index and ticket 05's meta line both read it.
- `releases.templ` takes the two-column layout only when there is at least one release; the empty state is unchanged.
- The index list is marked up once and used twice, not duplicated by hand in the template (a small templ component).

## Acceptance criteria

- [ ] The index lists every release on the page in list order with the right marker, date and total
- [ ] A draft shows "Not published" and no date; a release with no downloads shows no count
- [ ] Clicking a row scrolls to its card without the sticky header covering it
- [ ] Below 1024 px the disclosure replaces the aside and nothing overflows horizontally (checked at 390 and 820)
- [ ] An empty repository's page is unchanged
- [ ] Checked live at 1440, light and dark, against `mockups/releases.html`; the mock is updated in the same PR if the
      template departs from it
