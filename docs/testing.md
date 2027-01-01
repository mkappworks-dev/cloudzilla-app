# Testing

## What CI runs

- **Test** runs `go test -race ./...` with no database, so every test that needs Postgres skips itself. It takes 6 to 8
  minutes. It is the only job that runs `internal/backup` and `internal/seed` at all, so don't drop it as a duplicate of
  Integration.
- **Integration** starts a `postgres:18-alpine` service and checks that `cz-admin migrate` works on it. Then it runs
  `go test` with `TEST_DATABASE_DSN` set, on every package except `internal/backup` and `internal/seed`.

Integration leaves out only the database tests of `internal/backup` and `internal/seed`; the ones that need no database
still run in the Test job. With the database on, `backup` alone took 207 s of a ~5 min job on a 2-vCPU runner: it
migrates a database per test, and the seed runs bcrypt. Its round trips also need `pg_dump` and `pg_restore` of major 18
or newer, which the runner would have to install.

So no CI job runs the real round trips. They are the four in `internal/backup/roundtrip_test.go` and
`TestBackupThenRestore_WithTheRealPostgresTools` in `cmd/cz-admin`. Run them locally before each release. Also run them
when you change backup, restore or the schema that they dump.

Lint, Test, Integration and Build skip a pull request that changes only `CHANGELOG.md` and
`.release-please-manifest.json`, which is what a release changes. The push to `main` before it tested the same code. The
Scope job compares the files. GitHub counts a skipped job as passed. Before you merge a release, check that the last CI
run on `main` passed.

The `cz-admin` `backup`, `restore` and `seed` command tests do run in Integration. They use stand-in `pg_dump` and
`pg_restore` scripts, a scratch database and a three-user seed, and add about 8 s.

The `dev` build tag (the dev loop's disk-served assets, `/_dev/` routes and layout hook) is covered three ways:

- Lint runs golangci-lint a second time with `--build-tags dev`.
- Build runs `go build -tags dev ./...`.
- Test runs `go test -tags dev ./internal/assets/`.

Plain `go vet ./...` is not the check: it flags unkeyed struct literals in generated templ code, which golangci-lint
skips as generated. See [dev-loop](./dev-loop.md).

## Secret scanning tests

The push-protection tests push real packs, built by `internal/testutil/pushclient.go`, through both transports and
assert the exact ref-status text: `internal/handler/git_push_protection_test.go` (HTTP) and
`internal/ssh/push_protection_test.go` (SSH). They need Postgres for the alert tables, so they skip in the Test job. The
scanner's tests (`internal/secretscan`) need nothing. Before changing the push path, also run native `git push` against
a throwaway server, over HTTP with a token and over SSH. Read the refusal line, because the go-git client in the tests
cannot show what real git prints. See [secret-scanning](./secret-scanning.md).

## Running everything locally

```bash
make test-integration
```

This starts the test database and runs `go test ./...`, backup and seed included. Without `pg_dump` and `pg_restore`
(major 18 or newer) on `PATH`, the four real round-trip tests in `internal/backup/roundtrip_test.go` skip. Only the
stand-in scripts in `fakepg_test.go` run.

Packages are tested at the same time, so each package's test process makes its own database. It clones a migrated
template database, so you don't have to migrate the one in `TEST_DATABASE_DSN`. The Postgres role in `TEST_DATABASE_DSN`
needs the `CREATEDB` attribute.

- In a test, connect with `testutil.OpenTestDB`. It turns JIT off, as the server does.
- If a test needs a DSN, call `testutil.DSN`. Never use `TEST_DATABASE_DSN` directly.
- To run a slow test beside other tests, call `testutil.Parallel` first. The test then has its own database. Don't call
  it in a test that changes something of the whole process, such as the default logger, or that measures memory. Don't
  call it in a short test, because the clone takes longer than the test.
- All other tests in a package share one clone, and they share its connections. A setting that a test makes on a
  connection stays for the next test. Use `SET LOCAL` in a transaction instead of `SET`. If a test needs a database that
  no other test changes, call `testutil.OpenFreshTestDB`.
- Some work, such as sending a webhook, continues after the request ends. Before you check its result, call
  `testutil.WaitForBackground`. Don't use `time.Sleep`.

The names of the clones start with `cz_test_`. A later run drops each clone that is more than a minute old and has no
open connection. The name of the template is `cz_template_<digest of the migrations>`, and later runs use the same
template. If a migration changes, the next run makes a new template. You can drop the old templates at any time.

Run the backup and seed packages before changing `internal/backup`, `internal/seed` or the schema they dump.

## Local desktop accessibility checks

The local Playwright harness uses pinned Chromium and axe versions. It scans the desktop route list in light and dark at
1440px. It tests the repository selectors, milestone tabs and wiki reorder by keyboard, and project card moves by menu
and by dragging. `local-time.spec.js` checks dates in browser time zones on both sides of UTC. These checks are not part
of CI. Serious and critical findings fail unless their exact route, rule and target are documented in
`tests/a11y/allowlist.js`.

To run the browser checks locally, start a disposable server using the spec's unique ports, cookie name and storage
paths. Migrate it and seed with `cz-admin seed --users 12 --orgs 2 --repos 10`, then:

```sh
cd tests/a11y
npm ci
npx playwright install chromium
CZ_A11Y_BASE_URL=http://127.0.0.1:18631 npm test
```

Seed the same database the server reads: a server on an unseeded one sends `/login` to `/setup`, and global setup stops
there with that message. Use a throwaway instance: setup creates wiki pages and a gist. When fixing an allow-listed
finding, remove its entry; new exceptions should identify the affected node and explain why the issue remains.
`MAX_ALLOWED` in the allowlist caps its length and `axe.spec.js` fails above it, so the list only shrinks; lower the cap
with each removal.

A route may carry an `open(page)` hook that runs before axe. It is for markup that exists only while a menu is open (the
issue and pull request filter menus).

For the spec's visual harness, run `npm run screenshots` from `tests/a11y` against the same disposable server. It starts
the standing-mock server, builds its Tailwind CSS, and captures every listed real route and standing mock in both themes
at 1440px. Files go to `.cache/screenshots/<theme>/`; set `CZ_A11Y_SCREENSHOTS` to choose an evidence directory. The
mock server uses port 18633 and exits when capture finishes.
