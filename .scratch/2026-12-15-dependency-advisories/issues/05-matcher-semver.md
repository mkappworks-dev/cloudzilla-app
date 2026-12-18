# Match pins to advisories: SemVer ecosystems

Created: 2026-12-15
Category: enhancement
Status: done
Blocked by: 03, 04

See [spec](../spec.md).

## What to build

`AdvisoryService.ForDependencies(ctx, deps []model.RepoDependency)` returns, per dependency, a verdict, for `go`, `npm`
and `cargo`. PyPI and RubyGems return "not checked" until ticket 06.

- A verdict is one of `Checked` (with zero or more matched advisories), `NotChecked` (a range, an empty version, an
  unparseable version, or a manager with no loaded feed or no comparator) and carries a reason string for the UI:
  `range`, `no_version`, `unparseable`, `no_feed`, `unsupported`.
- `AdvisoryStore.ListAffected(ctx, pairs)` loads the `advisory_affected` rows for the (manager, package) pairs of the
  pinned dependencies in one batched query (`IN (...)` built with `strings.Join` over numbered `$N`), joined to
  `advisories`.
- A SemVer comparator in `internal/service` (Go's `v` prefix, pre-release ordering, build metadata ignored) and an OSV
  range evaluator: events `introduced`, `fixed`, `last_affected`, `limit`, with `introduced: "0"` meaning from the
  start; a range of type `SEMVER` or `ECOSYSTEM`; the explicit `versions` list matches by string equality first.
- A matched advisory carries id, summary, severity, the range it matched and the fixed version in that range.
- The **fix** for a dependency is the lowest version that is at or above every matching advisory's fixed version; none
  when any matching advisory has no fixed version.
- Table-driven tests: boundary versions (introduced is inclusive, fixed is exclusive), pre-releases, several ranges on
  one advisory, an advisory with no fix, a pin outside every range, and real OSV fixtures for one Go, one npm and one
  Rust advisory.
- `docs/dependency-advisories.md` "Matching" section.

## Acceptance criteria

- [x] `ForDependencies` answers for go, npm and cargo pins from a loaded feed
- [x] Ranges, empty versions and unparseable versions come back `NotChecked` with the right reason
- [x] A manager with no feed rows comes back `no_feed`, never `Checked` with zero advisories
- [x] Fix version computed across several advisories; none when one has no fix
- [x] One batched query per call, not one per dependency (test counts queries or asserts the SQL shape)
- [x] Unit tests for the comparator and evaluator; integration test against `TEST_DATABASE_DSN`
- [x] Docs section written

## Comments

Claude, 2026-12-15: `ForDependencies` sends two queries, the feed rows and the one batched advisory query; the
integration test pins that count with `testutil.OpenFreshCountingTestDB`, added for instance-wide tables. Checks run in
the order `no_version`, `range`, `no_feed`, `unsupported`, `unparseable`. Go fix and range versions are shown with the
`v` prefix the manifest uses. The Go, npm and Rust fixtures are hand-written in OSV's shape from the published
GHSA-449p-3h89-pw88, GHSA-jf85-cpcp-j695 and RUSTSEC-2021-0003 records, not downloaded copies.
