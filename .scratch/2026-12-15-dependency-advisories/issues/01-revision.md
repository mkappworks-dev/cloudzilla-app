# Record the revision an inventory describes

Created: 2026-12-15
Category: enhancement
Status: done
Blocked by: none

See [spec](../spec.md).

## What to build

Make the Dependencies page say which commit its list was read from.

- Migration (next free number): `repo_dependency_scans (repo_id PK REFERENCES repositories ON DELETE CASCADE,
  commit_sha TEXT NOT NULL, branch TEXT NOT NULL, scanned_at TIMESTAMPTZ NOT NULL DEFAULT NOW())`.
- `DependencyStore.Replace` writes the scan row in the same transaction as the dependency rows; a repository with no
  dependencies still gets a row. `DependencyStore` gains `GetScan(ctx, repoID)`.
- `DependencyService.ParseAndStore` resolves `repo.DefaultBranch` to a commit SHA once (`resolveRef` in
  `code_service_tree.go`) and reads every manifest at that SHA instead of the branch name. An empty repository records no
  scan, as today.
- `PageDependencies` lazy-parses when the repository has dependency rows but no scan row, through the existing
  `shouldLazyParseDeps` TTL, so older inventories get a revision on first view.
- The page shows, under the title, "Read from `abc1234` on `main`, <relative time>", the SHA linking to
  `/{owner}/{repo}/commit/{sha}`. With no scan row it says "Revision not recorded".
- `view.DependenciesData` gains a `Revision` view-model; `dependencies.templ` renders it. Do not touch the advisory
  columns (ticket 07).
- `mockups/dependencies.html` already shows the revision line and its "Revision not recorded" state
  (`?state=no-revision`); match the page to it, and `mockups/COVERAGE.md` if a state is added.
- `docs/code-browser.md` or a new `docs/dependency-advisories.md` section "Revision" records the rule.

## Acceptance criteria

- [x] Migration adds `repo_dependency_scans`; `Replace` writes it in the same transaction
- [x] `ParseAndStore` reads every manifest at one resolved SHA
- [x] A push to the default branch updates the SHA the page shows
- [x] A repository with rows and no scan re-parses once and then shows its revision
- [x] The page links the short SHA to the commit; "Revision not recorded" is the fallback
- [x] Tests: store round-trip, `ParseAndStore` records the SHA, handler renders the line
- [ ] The mock matches; checked light and dark at 1440

## Comments

Claude, 2026-12-15: The revision line shows only when the page has dependency groups, so a repository with no
dependencies keeps today's empty state (ticket 07's "page unchanged" criterion). The no-scan state uses the mock's
wording, "Revision not recorded. It is read again on the next push." The light/dark check at 1440 is done once on the
finished page in ticket 07, which ticks the last box here.
