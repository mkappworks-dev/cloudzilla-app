# CLAUDE.md — Cloudzilla

> ⚠️ **Alpha**: APIs, project structure, and conventions may change.

Self-hosted git forge. Go (chi, sqlx, go-git, cobra) + PostgreSQL; UI is server-rendered [Templ](https://templ.guide/)
with HTMX, Alpine.js, and Tailwind. Git transport (HTTP smart protocol + SSH) is pure Go — no `git` binary.

## Layering

Stores → Services → Handlers, strictly:

- `internal/store/` holds raw SQL; `internal/service/` holds business logic; `internal/handler/` calls services only.
- Handlers render with `h.render(w, r, component)` — a page from `internal/view/pages/` or a fragment from
  `internal/view/fragments/`. HTMX requests are detected with `r.Header.Get("HX-Request") == "true"`. JSON APIs use
  `writeJSON(w, status, v)`.
- View-model structs live in `internal/view/viewmodels_*.go`; pages embed `BasePage` from `basePage(r, h.Services)`.

## Commands

Targets live in the `Makefile` (`dev`, `build`, `migrate`, `seed`, `lint`, `test`, `test-integration`). Integration
tests need `TEST_DATABASE_DSN`; `make test-integration` starts the test DB and sets it.

## Templ

- Edit `.templ` files, then run `make generate-templ`. `_templ.go` files are generated output — regenerate them, keep
  hands off.
- Use `templ.Raw(...)` only for trusted HTML such as rendered Markdown.

## CSS

Tailwind v4 utilities only. `tailwind/input.css` is the whole config: `@theme` maps the tokens to utilities, and
`@source` scans only `internal/view/**/*.templ`, so a class that appears only in Go code isn't generated. Templates
outside `internal/view/` need their own `@source`.

`space-y-*` and `divide-y` style every child but the last: keep a rendered element last (hidden inputs, `<script>` and
`<dialog>` go first or outside), and use `flex flex-col gap-*` when rows toggle with `x-show`.

Mocks live in `mockups/` only (`make mockups`), never beside a spec in `.scratch/`: a new design is mocked there, and a
page's mock changes in the same PR as the page.

## Static assets

`cmd/server/frontend/` is embedded and served by `internal/assets`. Templates reference a file as
`assets.URL("/static/x.js")`, never as a literal path: the `?v=<content hash>` query is what lets browsers cache it for
a year.

`assets.Set` is an interface with two implementations, picked by the `dev` build tag: the release one walks the embedded
tree once at startup, and the dev one reads `cmd/server/frontend` from disk per request so a CSS or JS edit needs no
rebuild. See [dev-loop](./docs/dev-loop.md).

## Adding a feature

1. Migration in `internal/db/migrations/` (next sequential number).
2. Model in `internal/model/`.
3. Store method; wire into `Stores` in `internal/store/stores.go`.
4. Service method; wire into `Services` in `internal/service/services.go`.
5. Handler in `internal/handler/` (every `Page*` method goes in `<concern>_page_handler.go`; JSON and form-`POST`
   handlers stay in `<concern>_handler.go`).
6. View-model in `internal/view/viewmodels_*.go`; Templ component in `internal/view/`.
7. Route in `internal/router/router.go`; an API route goes under `/api/v1`, where changes only add
   ([ADR 0016](./docs/adr/0016-api-v1-only-gains-and-removals-are-announced-two-releases-ahead.md)). A route reachable
   before setup completes must also be added to the path check in `internal/middleware/setup.go`.

## PostgreSQL

Get new IDs via `RETURNING id` + `QueryRowContext().Scan()`. Nullable FKs use `sql.NullInt64`. Batch `IN (...)` is built
with `strings.Join` over numbered `$N` params.

## Comments

The default is no comment, in tests, `.templ`, JS and CSS too. Write one only for the _why_ the code can't show: a
hidden constraint, an invariant, a workaround, a surprise. One line by default.

- No doc comment that paraphrases a name or signature. Nothing here requires one on an exported identifier.
- No section banners, no restating a test's name, and no "requires `TEST_DATABASE_DSN`" headers on test files.
- Task, ticket, PR and history context goes in the commit message.
- When a change makes a comment wrong or moves the code it describes, fix or delete the comment in the same change.

### `DECISION(name):` comments

A comment that starts with `DECISION(name):` protects something whose loss could cause a bug, a security hole or lost
data. It says what must stay true and when it can go:
`// DECISION(csrf): Git routes drop cookies, because they skip the CSRF check. Remove only if they stop skipping it.`

The name is short, unique and has no spaces; when an ADR has the details, it is the ADR: `DECISION(ADR-0022):`. This is
Go's note form, used in every file type. `git grep 'DECISION('` lists them all.

- Never remove or change one in a cleanup, even when asked to "remove all comments". It goes only with the code or
  feature it protects, or when the user reverses the decision. Moving it unchanged is fine.
- When one goes or changes, say so in the PR description: `Decision removed: <name>. <why>`.
- Mark sparingly. Unmarked comments can be removed freely.

## Subsystem docs

Read the matching doc before working in an area:

- [architecture](./docs/architecture.md) — request flow, layers, project structure
- [git-transport](./docs/git-transport.md) — HTTP/SSH git, SSH key auth, `CanRead`/`CanWrite`/`CanManage`/`IsOwner`
- [access-control](./docs/access-control.md) — roles, setup, invites, login and Google OAuth, the IP allowlist
- [sso](./docs/sso.md) — LDAP and SAML sign-in, SCIM provisioning, account linking, group mapping, `/admin/sso`
- [private-branches](./docs/private-branches.md) — Invite lists, `RefView` (every Git, pull request or Run read takes
  one), strict commits, every read path
- [repo-rules](./docs/repo-rules.md) — tag protection and push rules, which server-side path each covers, refusals
- [git-lfs](./docs/git-lfs.md) — Batch API, per-repo links, LFS quotas and sweep
- [wiki](./docs/wiki.md) — `<repo>.wiki.git`, slugs and `.order`, permissions, quota
- [cli](./docs/cli.md) — the `cz` remote client and its token scopes
- [api-reference](./docs/api-reference.md) — JSON API endpoints
- [configuration](./docs/configuration.md) — config keys, `CZ_*` env vars, `cz-admin` commands
- [deployment](./docs/deployment.md) — Docker, bootstrap, backup and restore
- [code-browser](./docs/code-browser.md) — `CodeService`, ref resolution, `ErrEmptyRepo` → 404
- [code-navigation](./docs/code-navigation.md) — go to definition, references and a file's outline: parser,
  `symbol_files`, languages, limits
- [pr-merge](./docs/pr-merge.md) — `ff`/`merge`/`squash`, conflict detection
- [stacked-prs](./docs/stacked-prs.md) — Stacks: joining, restack engine, merging through a member, `cz stack`
- [repo-import](./docs/repo-import.md) — import jobs, issues/PRs/wiki/releases/discussions/packages from GitHub and
  GitLab, outside authors, SSRF guard, `import.*`
- [repo-mirrors](./docs/repo-mirrors.md) — pull mirrors: sync, scheduler, read-only guard, `mirror.*`
- [repo-rename](./docs/repo-rename.md) — rename rules, `repo_aliases` and redirects
- [username-rename](./docs/username-rename.md) — former names: hold, redirects, release; `owner_moves` journal
- [settings-file](./docs/settings-file.md) — repository settings as JSON: format, matching, preview and import
- [storage](./docs/storage.md) — local/S3 `Backend`, object layout, avatars, `cz-admin migrate-storage`
- [signed-commits](./docs/signed-commits.md) — `SignatureService` statuses, signing keys, instance-signed commits
- [secret-scanning](./docs/secret-scanning.md) — patterns, alerts, push protection, `czp_` auto-revoke
- [dependency-advisories](./docs/dependency-advisories.md) — dependency revision, registry links, OSV feed, matching
- [package-registry](./docs/package-registry.md) — `/v2` OCI registry and generic files, `packages:*` tokens, GC
- [ci](./docs/ci.md) — Workflows, Runs, `cz-runner`, services, outputs, caches, the Workflow token and `permissions`,
  secrets, environments, fork approval, `ci.*` limits
- [contributions](./docs/contributions.md) — who can open pull requests, issues and discussions and comment, approved
  contributors, bans; every new create path calls `ContributionService`
- [deleting](./docs/deleting.md) — deleting issues, pull requests and discussions, requests, `deleted_conversations`; a
  new table that names an item goes into `DeletionStore.Purge`
- [organizations](./docs/organizations.md) — `OrgService`; `/{owner}` resolves user first, then org
- [webhooks](./docs/webhooks.md) — events, HMAC signing, fire-and-forget `Dispatch`
- [notifications](./docs/notifications.md) — types; skipped when `actorID == authorID`
- [list-pattern](./docs/list-pattern.md) — filter, act per row, select many; `listquery` qualifiers
- [htmx-patterns](./docs/htmx-patterns.md) — fragments, attribute inheritance, error swaps, `hx-on`, toasts (htmx 4)
- [ui-overhaul-class-map](./docs/ui-overhaul-class-map.md) — mockup → token classes, Tailwind v3 → v4 names
- [mockups](./mockups/README.md) — standing mocks of the shipped pages, `make mockups`,
  [COVERAGE](./mockups/COVERAGE.md)
- [testing](./docs/testing.md) — what CI runs, `make test-integration`
- [dev-loop](./docs/dev-loop.md) — the `dev` build tag, disk-served assets, hot reload
- [roadmap](./docs/roadmap/README.md) — releases from v0.11.0 and their streams; read before picking what to build

## Formatting

`.md`, `.json`, `.yml` and `.yaml` files are formatted by Prettier (`.prettierrc.json`, version pinned in
`package.json`): `npm run fmt`. CI's `Format` job runs `npm run fmt:check`. Prose is wrapped at 120 columns with
`proseWrap: "always"`, so write a paragraph as one logical unit and let Prettier break the lines. It re-aligns tables
and reformats JSON and YAML code fences in place, so run it after editing a doc. `.scratch/` is excluded because tickets
carry machine-parsed `Status:` and `Blocked by:` lines that a reflow would merge into one paragraph.

## Branches

`<type>/<slug>`, where `type` is `feat`, `fix` (or `bug`), or `tech` — e.g. `feat/discussions`,
`fix/contributor-stats-sha-dedup`.

Worktrees go in `<main checkout>/.worktrees/<type>+<slug>` (gitignored), mirroring the branch:
`git worktree add .worktrees/fix+foo -b fix/foo`. From inside another worktree (e.g. one under `.claude/worktrees/`),
pass the main checkout's absolute path, or the new one nests inside that worktree.

A Claude Code session can enter one `.worktrees/` checkout only: `EnterWorktree` refuses a second, and its Bash guard
refuses git in any other worktree. Start a new session for each new worktree, or `git switch` inside the current one.

## Pull requests

- Title: Conventional Commits, enforced by `.github/workflows/pr-title-lint.yml` — e.g.
  `feat(releases): asset download counts and latest-release redirect`.
- Body: write it with the plugin's `pr` skill and
  [`.github/pull_request_template.md`](./.github/pull_request_template.md), ticking only the checklist items that apply
  and striking through the rest (`- [ ] ~~item~~`) so a reviewer can tell "not applicable" from "forgot".

## Agent skills

### Issue tracker

Before creating, reading, triaging or finishing a spec or ticket (markdown under `.scratch/`), read
`docs/agents/issue-tracker.md`.

### Workflow

`/to-spec` → `/to-tickets` → `/triage` → `/implement` (or `/implement-spec` when several tickets are unblocked) →
`/code-review`, from the `mattpocock-skills` plugin; `/grill-with-docs` first for non-trivial work. Step table and
install command: [CONTRIBUTING.md](./CONTRIBUTING.md#planning-workflow-claude-code).

### Triage labels

New work enters through the tracker as a spec and tickets under `.scratch/`. `/to-spec` and `/to-tickets` output is
already `ready-for-agent`; run `/triage` on anything else (a bug, a rough idea, a ticket with no `Status:`) before any
code.

When setting a triage role, write it on the ticket's `Status:` line as `needs-triage`, `needs-info`, `ready-for-agent`,
`ready-for-human` or `wontfix`. See `docs/agents/triage-labels.md`.

### Domain docs

Before using the domain glossary (`GLOSSARY.md`) or ADRs (`docs/adr/`), read `docs/agents/domain.md`.
