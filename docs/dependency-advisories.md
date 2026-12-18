# Dependency advisories

`/{owner}/{repo}/network/dependencies` lists the packages declared in the default branch's root manifests. This doc
covers which commit that list was read from and the registry links. Code: `internal/service/dependency_service.go`,
`internal/service/advisory_*.go`, `internal/store/dependency_store.go`, `internal/store/advisory_store.go`,
`internal/handler/dependency_page_handler.go` and `cmd/cz-admin/advisories.go`.

## Revision

`DependencyService.ParseAndStore` resolves the default branch to one commit SHA and reads every manifest at that SHA, so
the rows and the revision cannot disagree. `DependencyStore.Replace` writes the rows and a `repo_dependency_scans` row
(migration 172: commit SHA, branch name, time of the parse) in one transaction. A repository with no dependencies still
gets a scan row; an empty repository, or one whose default branch does not exist, gets none.

A push to the default branch and a mirror sync re-parse. The page shows "Read from `abc1234` on `main`, 3 hours ago",
linking the SHA to `/{owner}/{repo}/commit/{sha}`. A repository whose rows predate the scan table has rows and no scan
row: the page re-reads it once through the lazy-parse path (at most once an hour per repository, per process) and says
"Revision not recorded" until a read succeeds.

## Registry links

Each package name links to its registry page, built locally by `service.RegistryURL` with no request:

| Manager    | Default base                    | Name                                            |
| ---------- | ------------------------------- | ----------------------------------------------- |
| `go`       | `https://pkg.go.dev`            | the module path, as is                          |
| `npm`      | `https://www.npmjs.com/package` | as is, a scope too (`@types/node`)              |
| `pip`      | `https://pypi.org/project`      | normalised: lowercase, runs of `-_.` to one `-` |
| `cargo`    | `https://crates.io/crates`      | as is                                           |
| `rubygems` | `https://rubygems.org/gems`     | as is                                           |

Each `/`-separated segment of the name is path-escaped. `advisories.registry_urls.<mgr>` points one manager at a private
registry, leaving the others; a base that is not an absolute http(s) URL, or a manager not in the table, fails startup
with an error naming the key. `advisories.external_links = false` renders every package name as text.

## Exact pins

Advisories are checked only for a dependency whose declared version is one exact release. The stored `version` cannot
say so (the `package.json` parser strips `^~>=`, so `4.1.0` may have been `^4.1.0`), so each parser sets
`repo_dependencies.pinned` (migration 174) from the manifest's original text and leaves the displayed version as it was:

| Manifest                                                             | Pinned when the requirement is                                                                            |
| -------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------- |
| `go.mod`, `Gemfile.lock`                                             | always                                                                                                    |
| `package.json`                                                       | a bare `1.2.3` or `=1.2.3` (a pre-release too); not `^`, `~`, `>`, `<`, `*`, `x`, a range, a tag or a URL |
| `Gemfile`                                                            | a bare `1.2.3` or `= 1.2.3`, and no second version string; not `~>` or `>=`                               |
| `requirements.txt`, `pyproject.toml` (PEP 621 and Poetry), `Pipfile` | `==` or `===` of one release, no `*` and no second clause; Poetry's bare `1.2.3` is a caret               |
| `Cargo.toml`                                                         | `=1.2.3`; a bare `1.2.3` is a caret requirement                                                           |

A missing version is never pinned. Rows written before migration 174 default to unpinned and read "not checked" until
the repository's next push to its default branch (or mirror sync) re-parses them. Nothing re-parses them in bulk.

## Advisory feed

The instance never asks an advisory service about a package: advisories come from an offline OSV dump that an
administrator loads with `cz-admin advisories sync --from <dir|zip|https-url>`. Nothing on the server sends a package
name or version anywhere, there is no scheduler, and re-running `sync` with a newer dump is the update path.

`--from` takes a directory (read recursively: every `.json` document and every `.zip` of them), a zip (such as
`<Ecosystem>/all.zip` from `osv-vulnerabilities.storage.googleapis.com`), a single `.json` document, or an `https` URL
of a zip. The command itself fetches a URL, with a 15-minute timeout and a 1 GiB cap; a plain `http` URL is refused.

To carry a feed into an air-gapped install, download the dumps on a connected machine:

```bash
for eco in Go npm PyPI crates.io RubyGems; do
  curl -fsSLo "osv/$eco.zip" "https://osv-vulnerabilities.storage.googleapis.com/$eco/all.zip"
done
```

copy the `osv/` directory across, and run `cz-admin advisories sync --from osv/`.

| OSV ecosystem | Package manager |
| ------------- | --------------- |
| `Go`          | `go`            |
| `npm`         | `npm`           |
| `PyPI`        | `pip`           |
| `crates.io`   | `cargo`         |
| `RubyGems`    | `rubygems`      |

Rules (migration 173: `advisories`, `advisory_affected`, `advisory_feeds`):

- **Replace per ecosystem.** Each ecosystem found in the input replaces that ecosystem's `advisory_affected` rows and
  its `advisory_feeds` row in one transaction; a failure leaves the previous feed. Ecosystems absent from the input are
  untouched. An ecosystem whose documents are all withdrawn or GIT-only still counts as found and is emptied. An
  advisory left with no affected rows is deleted. A sync is idempotent.
- **Skipped and counted:** `withdrawn` advisories, `affected` entries whose only ranges are of type `GIT`, entries in an
  ecosystem not in the table above, and documents that do not parse (or exceed 16 MiB). A bad document never aborts a
  sync.
- **Kept:** `SEMVER` and `ECOSYSTEM` ranges with their `introduced`, `fixed`, `last_affected` and `limit` events, and
  the explicit `versions` list. `GIT` ranges beside them are dropped.
- **Severity:** `database_specific.severity` when it is `LOW`, `MODERATE`, `HIGH` or `CRITICAL`, stored lowercase;
  anything else is `unknown`. CVSS vectors are not scored.
- **Names:** `pip` package names are normalised as in [Registry links](#registry-links); others are stored as given.
- **Duplicates:** when one input holds the same OSV id twice, the copy with the later `modified` time wins.

`cz-admin advisories status` lists each ecosystem's advisory count, sync time and source (a URL without its query).

## Matching

Matching runs when the page renders, not when manifests are parsed, so loading a new feed updates every repository's
flags with no re-parse. `AdvisoryService.ForDependencies` returns one verdict per dependency from two queries: the feed
rows, and one batched `(package_mgr, package) IN (...)` query over the pinned dependencies' packages
(`AdvisoryStore.ListAffected`).

A dependency is **not checked**, with a reason, when:

| Reason        | When                                                                                   |
| ------------- | -------------------------------------------------------------------------------------- |
| `no_version`  | the manifest names no version                                                          |
| `range`       | the version is not an exact pin (see [Exact pins](#exact-pins))                        |
| `no_feed`     | no feed of the manager's ecosystem is loaded                                           |
| `unsupported` | the manager has no version order                                                       |
| `unparseable` | the pinned version does not parse under the manager's order (a leading `=` is ignored) |

A manager with no feed is never "checked with no advisories". Otherwise the verdict is **checked**, with zero or more
matched advisories.

Version orders:

| Manager    | Order                                                                                                     |
| ---------- | --------------------------------------------------------------------------------------------------------- |
| `go`       | SemVer 2.0 with Go's `v` prefix (OSV's Go ranges omit it); pseudo-versions order as SemVer pre-releases   |
| `npm`      | SemVer 2.0                                                                                                |
| `cargo`    | SemVer 2.0                                                                                                |
| `pip`      | PEP 440: epoch, release of any length (trailing zeros ignored), pre, post and dev releases; local ignored |
| `rubygems` | `Gem::Version`: dotted numeric and letter segments; a segment with a letter is a pre-release              |

SemVer needs exactly `MAJOR.MINOR.PATCH`; build metadata (`+incompatible`) is ignored. PEP 440 accepts the spellings it
normalises (`1.0-alpha1` is `1.0a1`, `1.0-1` is `1.0.post1`). Under gem order `-` reads as `.pre.` and `1.0` equals
`1.0.0`; a platform suffix a `Gemfile.lock` appends to a native gem (`1.15.4-x86_64-linux`) is dropped before parsing.
`pip` names are normalised on both sides. Every manager with a feed has an order, so `unsupported` does not occur today.

An affected entry matches when the explicit `versions` list holds the pin (by string or by order), or when a range holds
it. A range is evaluated as OSV specifies: its events are sorted by version (`introduced: "0"` first) and walked; an
`introduced` at or below the pin turns "affected" on, a `fixed` or `limit` at or below it turns it off, and a
`last_affected` below it turns it off. So `introduced` is inclusive and `fixed` exclusive.

Each matched advisory carries its id, summary, severity, the range that matched (`≥ 10.0.0, < 10.9.3`, `< v5.11.0`,
`≤ 1.2.3`, or the listed version) and that range's fixed version. One advisory matches a dependency at most once. The
dependency's **fix** is the highest of its matches' fixed versions, the lowest release that clears them all; there is
none when any match has no fixed version.

## Page

`PageDependencies` loads the feed rows and, when any feed is loaded, the verdicts; anyone who can read the repository
sees them, with no new permission. A repository with no dependencies shows the same empty state as before.

- **Revision line** under the title (see [Revision](#revision)), then a **summary line**: `N vulnerable dependencies`,
  `M advisories · 1 critical, 2 high` (distinct advisories, worst severity first), and a **Vulnerable only** link to
  `?show=vulnerable`. The filter keeps only rows with a matched advisory and drops groups left empty; when none is left
  it says "No vulnerable dependencies in the checked versions" and how many dependencies were not checked. Its link back
  reads **All dependencies**. The counts are taken before the filter.
- **Notices.** With no feed loaded there is no summary and no Advisories column, and a notice says vulnerabilities are
  not checked: a superadmin is shown `cz-admin advisories sync --from <path>`, anyone else is asked to find an
  administrator. When the oldest feed of a manager the repository uses was synced longer ago than
  `advisories.stale_after`, a warning gives its date.
- **Table.** Columns Package (`w-[50%]`), Type (`w-24`), Version (`w-40`) and Advisories (the rest) in a `table-fixed`
  table, so the Advisories column starts at the same x in every group; `go` has no dev split and keeps an empty Type
  column with an `sr-only` header. Rows are top-aligned.
- **Advisories cell.** A vulnerable row shows a badge with the count and worst severity (`2 · high`: critical and high
  in the destructive tone, moderate in warning, low and unknown muted; the severity is always in the text), `Fix: x.y.z`
  when a fix exists, and a `<details>` listing each advisory's id, summary, severity, matched range and fixed version.
  The id links to `https://osv.dev/vulnerability/<id>` unless `advisories.external_links` is off. A checked row with no
  match says "No known advisories"; an unchecked one says "Not checked" (or "Not checked: no PyPI feed") with the reason
  in its `title`. A group with a range row gets a footnote explaining "not checked".

[`mockups/dependencies.html`](../mockups/dependencies.html) is the standing mock, with `?state=no-feed`, `stale`,
`no-revision` and `?show=vulnerable`.
