# Record which dependencies are pinned

Created: 2026-12-15
Category: enhancement
Status: done
Blocked by: none

See [spec](../spec.md).

## What to build

Advisory matching needs to know whether a row's version is one exact release. The stored text cannot say: the
`package.json` parser strips `^~>=` (`parsePackageJSONSafe`), so `4.1.0` may have been `^4.1.0`.

- Migration (next free number): `ALTER TABLE repo_dependencies ADD COLUMN pinned BOOLEAN NOT NULL DEFAULT FALSE`.
- `model.RepoDependency.Pinned`; `DependencyStore.Replace` writes it (the insert has 6 params per row, so lower the
  chunk size to stay under the parameter limit) and `ListByRepo` reads it.
- Each parser sets `Pinned` from the original text, leaving `Version` untouched:
  - `go.mod`, `Gemfile.lock`: always pinned.
  - `package.json`: a bare `1.2.3` or `=1.2.3`; not `^`, `~`, `>`, `<`, `*`, `x`, a range, a tag or a URL.
  - `Gemfile`: only `= 1.2.3`; `~>`, `>=` and a missing version are not.
  - `requirements.txt`, `pyproject.toml` (PEP 621 and Poetry), `Pipfile`: `==` and `===` of a plain release (no `*`
    wildcard); Poetry's bare `1.2.3` is a caret, so not pinned.
  - `Cargo.toml`: only `=1.2.3`; a bare `1.2.3` is a caret requirement.
- Existing rows default to `false` and pick up the real value on the repository's next push to its default branch, so
  until then they read "not checked: range". Nothing re-parses them in bulk; state it in `docs/dependency-advisories.md`.
- Table-driven parser tests for each manifest cover pinned and unpinned lines, including the npm case that motivated
  the column.

## Acceptance criteria

- [x] Migration, model, store (read and write) carry `pinned`
- [x] Each of the eight manifests sets `Pinned` per the rules above, with tests
- [x] The displayed `Version` text is unchanged for every manifest
- [x] A chunked insert of more than 1000 rows still works (test with a large set)
- [x] `docs/dependency-advisories.md` "Exact pins" section states the rules and the existing-rows caveat

## Comments

Claude, 2026-12-15: The spec says `Gemfile` is pinned for "a bare or `=` version" while this ticket says "only
`= 1.2.3`". RubyGems reads a bare requirement as `=`, so I followed the spec: a bare `1.2.3` and `= 1.2.3` are pinned,
unless a second version string adds a clause. Two existing quirks stay because the displayed version must not change:
`requirements.txt` shows `idna===3.4` as `=3.4`, and `Cargo.toml` shows `=1.6.0` with its `=`; matching strips a
leading `=` before parsing. The insert chunk drops to 500 rows (3000 parameters).
