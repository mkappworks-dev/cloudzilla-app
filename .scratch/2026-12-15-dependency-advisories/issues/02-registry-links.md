# Link packages to their registry

Created: 2026-12-15
Category: enhancement
Status: done
Blocked by: none

See [spec](../spec.md).

## What to build

Each package name on the Dependencies page links to its public registry page, built locally with no request.

- Config (`internal/config/config.go`): `advisories.external_links` (bool, default `true`) and
  `advisories.registry_urls` (map manager → base URL, defaults per the spec), each with its `CZ_ADVISORIES_*` env
  mapping. Validation: a base URL must be `http` or `https`, with a host.
- A pure `registryURL(mgr, pkg string, cfg) (string, bool)` in `internal/service` (or `internal/view`): `pip` names are
  normalised (lowercase, runs of `-_.` to `-`); a Go module path and an npm scope (`@scope/name`) are appended as is,
  each path segment escaped. It returns `false` for an unknown manager or when `external_links` is off.
- `components.DependencyRow` gains `RegistryURL`; `groupDependencies` fills it. `dependency_group.templ` renders the
  package as `<a href=… rel="noopener noreferrer" target="_blank">` with the external-link icon the app already uses,
  and plain text when the URL is empty.
- `docs/configuration.md` rows for the three keys; a "Registry links" section in `docs/dependency-advisories.md`
  (create it; add it to the subsystem list in `CLAUDE.md`).
- `mockups/dependencies.html` already shows the link and icon; match the page to it.

## Acceptance criteria

- [x] Links for go, npm (scoped too), pip, cargo and rubygems match the spec's bases
- [x] `external_links = false` renders every package as text
- [x] An override in `registry_urls.npm` changes the npm links only
- [x] A bad base URL fails startup with an error naming the key
- [x] Tests: `registryURL` table, config validation, templ renders the anchor and its absence
- [x] Config docs, `docs/dependency-advisories.md` and the mock match; light and dark at 1440

## Comments

Claude, 2026-12-15: `registryURL` is exported as `service.RegistryURL` (the handler calls it), with
`service.NormalizePipName` beside it for ticket 03's ingest. The npm base is `https://www.npmjs.com/package`, as in the
mock. A `registry_urls` key naming a manager outside the five also fails startup. The light/dark check at 1440 is done
on the finished page in ticket 07, which ticks the last box here.
