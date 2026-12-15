# Dependency advisories

`/{owner}/{repo}/network/dependencies` lists the packages declared in the default branch's root manifests. This doc
covers which commit that list was read from and the registry links. Code: `internal/service/dependency_service.go`,
`internal/store/dependency_store.go` and `internal/handler/dependency_page_handler.go`.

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
