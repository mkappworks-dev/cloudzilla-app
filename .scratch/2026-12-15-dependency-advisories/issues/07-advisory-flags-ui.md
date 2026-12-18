# Advisory flags on the dependency page

Created: 2026-12-15
Category: enhancement
Status: done
Blocked by: 01, 02, 05

See [spec](../spec.md). Layout: [`mockups/dependencies.html`](../../../mockups/dependencies.html).

## What to build

Show each dependency's advisory verdict, a summary and the feed state on `PageDependencies`.

- `PageDependencies` calls `AdvisoryService.ForDependencies` and `FeedStatus`; `groupDependencies` puts a verdict on each
  `components.DependencyRow` (worst severity, advisory count, fix version, the advisories for the `<details>`, or the
  not-checked reason).
- `dependency_group.templ` gains an **Advisories** column (hidden entirely when no feed is loaded, so the table is as
  today): `2 · high` in a destructive-toned badge, severity tones for critical/high/moderate/low/unknown, a "Fix: x.y.z"
  note when one exists, and "not checked" in muted text with a `title` giving the reason ("a version range", "no
  version", "no PyPI feed"). An expandable `<details>` row lists id, summary, severity, affected range and fixed
  version; the id links to `https://osv.dev/vulnerability/<id>` only when `advisories.external_links` is on. A package
  with one advisory and a pinned version stays one row tall until opened.
- Table layout: columns Package, Type (only where `TracksDev`), Version, Advisories. From `md` up the table is
  `table-fixed` and every column lines up across groups (a group with no Type column, `go`, keeps an empty Type cell
  with an `sr-only` header): at `lg` Package `w-[50%]`, Type `w-24`, Version `w-40`, Advisories the rest; at `md`
  Package takes the rest, Type `w-20`, Version `w-28`, Advisories `w-56`. Below `md` the header is hidden and each row
  stacks: the package on its own line, then the Type badge and version, then the advisory cell (the empty go Type cell
  is hidden). Rows are top-aligned. This moves Type before Version on the shipped page.
- A summary line under the title: `N vulnerable dependencies · M advisories · 1 critical, 2 high` and a **Vulnerable
  only** link to `?show=vulnerable` (and back). The filter drops non-vulnerable rows and groups left empty; an empty
  result says "No vulnerable dependencies in the checked versions" and states how many were not checked.
- Notices above the groups: no feed loaded (names `cz-admin advisories sync` for a superadmin, "Ask an administrator to
  load an advisory feed" for others); feed older than `advisories.stale_after` ("Advisory data last updated <date>").
- Colour is never the only signal: severity is also in the badge text; the not-checked marker has text; focus and
  keyboard work on the `<details>`.
- `mockups/dependencies.html` already holds the target layout and its states (`?state=no-feed`, `stale`, `no-revision`,
  `?show=vulnerable`); match the page to it, and update `mockups/COVERAGE.md` and `mockups/index.html` if a state is
  listed. This ticket is the last of the stream, so the mock and the page agree when it is done.
- Handler tests for each notice, the filter and an unchecked row; a templ render test per verdict. Update
  `docs/dependency-advisories.md` "Page" section.
- Verify on a throwaway server seeded with a repository whose `package.json` and `go.mod` pin a known-vulnerable version
  and a hand-made OSV fixture, in light and dark at 1440; do not seed the shared dev database.

## Acceptance criteria

- [x] Vulnerable, fixed-available, clean, not-checked and no-feed rows each render as in the mock
- [x] The summary counts match the rows; `?show=vulnerable` filters and its empty state reads correctly
- [x] No-feed and stale-feed notices show; an administrator and a reader see their own wording
- [x] With `advisories.external_links = false` no advisory id is a link
- [x] The column is absent when no feed is loaded, and the page is unchanged for a repository with no dependencies
- [x] The standing mock matches the page; checked light and dark at 1440 on the mock and the real page
- [x] Tests for handler, templ and the filter

## Comments

Claude, 2026-12-15: Checked on a throwaway server (scratch database, `cz-admin seed`, unique cookie name) with a seeded
repository whose `go.mod`, `package.json` and `requirements.txt` pin go-git v5.4.2, mermaid 10.9.0 and jinja2 3.1.4,
and a hand-made Go and npm OSV fixture: default, `?show=vulnerable`, details open, stale feed and no feed, at 1440 in
light and dark, against `mockups/dependencies.html`. The column x positions are identical to the mock in every group,
a `<summary>` opens with Enter, and a signed-out reader and the superadmin each see their own no-feed wording. Choices
the mock leaves open: moderate badges use the warning tone, low and unknown the muted one; the group footnote shows
only for a range row, as in the mock, and the old "any version" footnote stays only while no feed is loaded; the
stale notice uses the oldest feed among the managers the repository uses; summary counts are distinct advisories and
are taken before the filter; the group header counts the rows shown. `mockups/index.html` now lists the mock's states.

- Claude, 2026-12-15: the table was fixed-width only, which squeezed Advisories to ~100px at 768 and overflowed on
  mobile. Made it responsive (above) in the templ and `mockups/dependencies.html`, and checked the real page against the
  mock at 1440, 768 and 375 in light and dark: column positions match and there is no horizontal scroll.
