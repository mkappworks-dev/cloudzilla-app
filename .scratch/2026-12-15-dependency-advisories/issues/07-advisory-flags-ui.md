# Advisory flags on the dependency page

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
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
- Table layout: columns Package, Type (only where `TracksDev`), Version, Advisories, so Advisories starts at the same x in
  every group. `table-fixed`, Package `w-[50%]`, Type `w-24`, Version `w-40`, Advisories takes the rest. A group with
  no Type column (`go`) keeps an empty `w-24` cell with an `sr-only` header, so every column lines up across groups. Rows are top-aligned (`align-top`).
  This moves Type before Version on the shipped page.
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

- [ ] Vulnerable, fixed-available, clean, not-checked and no-feed rows each render as in the mock
- [ ] The summary counts match the rows; `?show=vulnerable` filters and its empty state reads correctly
- [ ] No-feed and stale-feed notices show; an administrator and a reader see their own wording
- [ ] With `advisories.external_links = false` no advisory id is a link
- [ ] The column is absent when no feed is loaded, and the page is unchanged for a repository with no dependencies
- [ ] The standing mock matches the page; checked light and dark at 1440 on the mock and the real page
- [ ] Tests for handler, templ and the filter
