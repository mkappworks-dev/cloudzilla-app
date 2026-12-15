# Dependency advisories

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent

From the wave 10 re-score's feature gaps, item 7: "dependency advisories and registry links"
([audit](../2026-11-06-uiux-desktop-9.5/audit.md)).

## Problem

`/{owner}/{repo}/network/dependencies` lists package, declared version and dev/prod, and nothing else. A reader cannot
tell whether a pinned version has a known vulnerability, cannot jump to the package's registry page, and cannot tell
which commit the list was read from: `ParseAndStore` reads the default branch by name and records no revision, so after
a failed or skipped parse the page can describe a head that is long gone.

## Decisions

### Where advisory data comes from

- **An offline feed, loaded by `cz-admin`.** The instance never contacts an advisory service on its own: no request
  carries a package name off the instance, and an air-gapped install works by carrying the files in. Chosen over the
  online OSV API (leaks every package and version, needs egress) and over syncing the GitHub Advisory Database
  repository (a large repository that duplicates the OSV dump).
- **Format: OSV.** `cz-admin advisories sync --from <dir|zip|https-url>` reads OSV per-ecosystem dumps (the
  `<Ecosystem>/all.zip` files at `osv-vulnerabilities.storage.googleapis.com`, or a directory or zip of OSV JSON
  documents). A URL is fetched by the admin's own command, never by the server.
- **A sync replaces one ecosystem.** Each ecosystem found in the input replaces that ecosystem's advisories in one
  transaction; the others are untouched. A sync is idempotent, and re-running it with a newer dump is the update path.
- **No feed means no flags.** Until a sync has run, the page says no advisory feed is loaded; it never shows a
  dependency as safe. There is no scheduler and no built-in refresh.
- **Ecosystem map.** `go` → `Go`, `npm` → `npm`, `pip` → `PyPI`, `cargo` → `crates.io`, `rubygems` → `RubyGems`. Other
  OSV ecosystems in the input are skipped and counted.
- **Skipped advisories.** `withdrawn` advisories, and `affected` entries whose ranges are only of type `GIT`.
- **Severity.** `database_specific.severity` when it is `LOW`, `MODERATE`, `HIGH` or `CRITICAL`, stored as `low`,
  `moderate`, `high`, `critical`; otherwise `unknown`. CVSS vectors are not scored.

### Matching

- **Matching runs at page render, not at parse time.** Flags come from joining the repository's dependency rows to the
  advisory tables, so loading a new feed updates every repository's flags with no re-parse.
- **Exact pins only.** A dependency is checked only when its declared version is one exact release. A range
  (`^1.2.0`, `>=2`, `~=1.4`) or an empty version shows a neutral "not checked" marker, never "no known advisories".
- **A `pinned` column records it.** The npm parser strips `^~>=` from the stored version, so `4.1.0` in a row could be
  `^4.1.0`; `repo_dependencies.pinned` is set by each parser from the original text and is what matching reads. `go.mod`
  and `Gemfile.lock` are always pinned; `package.json` and `Gemfile` when the text is a bare or `=` version;
  `requirements.txt`, `pyproject.toml` and `Pipfile` for `==` and `===`; `Cargo.toml` only for an `=` requirement.
- **Per-ecosystem version order.** SemVer (with Go's `v` prefix) for `go`, `npm` and `cargo`; PEP 440 for `pip`; gem
  version order for `rubygems`. OSV `SEMVER` and `ECOSYSTEM` range events and the explicit `versions` list are read.
  A version that does not parse under its ecosystem's order is "not checked".
- **"Outdated" means "a fix exists".** A dependency is flagged **Fix available** when a matching advisory names a fixed
  version; the row shows the lowest version that clears every matching advisory. There is no "a newer release exists"
  flag: nothing on the instance knows a package's latest version, and a latest-version feed is a follow-up.
- **Package names** match as stored, except `pip`, whose names are normalised (lowercase, runs of `-_.` to `-`) on both
  sides.

### The page

- **Per row:** the package name links to its registry page; an Advisory cell shows the worst severity and the count
  (`2 · high`), or "Fix available" beside it, or "not checked" for a range. A row's advisories open inline
  (`<details>`) with id, summary, severity, affected range and fixed version.
- **Summary line** under the title: `N vulnerable dependencies · M advisories` with a count per severity, and a
  `?show=vulnerable` filter that keeps only vulnerable rows.
- **Feed states** on the page: no feed loaded; feed loaded but older than `advisories.stale_after`; and, per ecosystem,
  an ecosystem with no feed ("not checked: no PyPI feed").
- **Revision line** under the title: "Read from `abc1234` on `main`, 3 hours ago", linking to the commit. A repository
  whose inventory predates the revision record says "Revision not recorded" and re-reads once through the existing
  lazy-parse path.
- **Registry links** are built locally, with no request. Bases: `go` pkg.go.dev, `npm` npmjs.com/package, `pip`
  pypi.org/project, `cargo` crates.io/crates, `rubygems` rubygems.org/gems. `advisories.external_links = false` removes
  every outbound link (registry pages and `osv.dev/vulnerability/<id>`) for an air-gapped install, and
  `advisories.registry_urls.<mgr>` points a manager at a private registry.
- **Visibility.** Anyone who can read the repository sees the flags; there is no new permission.

### Revision

- A new `repo_dependency_scans` row per repository holds the default-branch commit SHA, the branch name and the time of
  the last successful parse. `ParseAndStore` resolves the branch to a SHA once and reads every manifest at that SHA, so
  the rows and the revision cannot disagree. The page links the SHA to `/{owner}/{repo}/commit/{sha}`.

## Configuration

| Key                                | Default                              | Meaning                                                 |
| ---------------------------------- | ------------------------------------ | ------------------------------------------------------- |
| `advisories.stale_after`           | `720h`                               | Age after which a feed is called out of date on a page  |
| `advisories.external_links`        | `true`                               | Registry and advisory links; `false` for air-gapped use |
| `advisories.registry_urls.<mgr>`   | the public registry (see Decisions)  | Base URL for a manager's package links                  |

Each has a `CZ_ADVISORIES_*` env var through the usual mapping, a row in `docs/configuration.md`, and a validation
error naming the key.

## Out of scope

Notifications and Security-tab alerts for new advisories, a JSON API, pull request checks, transitive dependencies and
lockfile resolution (`package-lock.json`, `poetry.lock`, `Cargo.lock`), manifests below the repository root, CVSS
scoring, a latest-version feed and a true "outdated" flag, automatic feed refresh, GIT-range matching, and per-repository
ignore lists.

## Tickets

| #   | Ticket                                                            | Blocked by |
| --- | ----------------------------------------------------------------- | ---------- |
| 01  | [Record the revision an inventory describes](issues/01-revision.md) | none       |
| 02  | [Link packages to their registry](issues/02-registry-links.md)      | none       |
| 03  | [Advisory store and `cz-admin advisories`](issues/03-advisory-feed.md) | none    |
| 04  | [Record which dependencies are pinned](issues/04-pinned-flag.md)    | none       |
| 05  | [Match pins to advisories: SemVer ecosystems](issues/05-matcher-semver.md) | 03, 04 |
| 06  | [Match pins to advisories: PyPI and RubyGems](issues/06-matcher-pep440-gem.md) | 05 |
| 07  | [Advisory flags on the dependency page](issues/07-advisory-flags-ui.md) | 01, 02, 05 |

## Mock

[`mockups/dependencies.html`](../../mockups/dependencies.html) was replaced with the target layout of the whole feature
(`?state=no-feed`, `stale`, `no-revision`; `?show=vulnerable` filters), so until ticket 07 lands it is ahead of the
app: it shows the revision line, registry links, the Advisories column and the Type-before-Version order. Tickets 01 and
02 match their slice of it; ticket 07 finishes the match.
