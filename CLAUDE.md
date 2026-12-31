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

## Views

Edit `.templ` files, then run `make generate-templ`; `_templ.go` files are generated output, so keep hands off. Use
`templ.Raw(...)` only for trusted HTML such as rendered Markdown. CSS and static-asset rules are in
`internal/view/CLAUDE.md`: read it before adding a template, script or style.

Mocks live in `mockups/` only (`make mockups`), never beside a spec in `.scratch/`: a new design is mocked there, and a
page's mock changes in the same PR as the page.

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

Read the matching `docs/<topic>.md` before working in an area. The names say what they cover, except:

- `access-control` also holds login, invites, Google OAuth and the IP allowlist; `sso` holds LDAP, SAML and SCIM.
- `git-transport` defines `CanRead`/`CanWrite`/`CanManage`/`IsOwner`; `code-browser` holds ref resolution.
- `configuration` lists config keys, `CZ_*` variables and `cz-admin` commands; `cli` is the `cz` client.
- `ui-conventions` says which button, badge and form footer to use, and gives the Tailwind v4 names.
- `list-pattern` (filters, row actions, `listquery`) and `htmx-patterns` (htmx 4) apply to any page.
- `mockups/README.md` covers the standing mocks; `docs/roadmap/README.md` says what to build next.

Rules that reach beyond their own area:

- Every Git, pull request or Run read takes a `RefView` ([private-branches](./docs/private-branches.md)).
- Every new create path for pull requests, issues, discussions or comments calls `ContributionService`
  ([contributions](./docs/contributions.md)).
- A new table that names an issue, pull request or discussion goes into `DeletionStore.Purge`
  ([deleting](./docs/deleting.md)).

## Formatting

Prettier formats `.md`, `.json`, `.yml` and `.yaml`; CI's `Format` job fails on a difference, so run `npm run fmt` after
editing one. Write a paragraph as one unit and let Prettier wrap it.

## Writing docs

One fact per sentence, 25 words at most (20 in an instruction). Active voice, `GLOSSARY.md` terms, no idioms, steps as a
numbered list. Accuracy wins: split a sentence, never drop a fact. Full rules:
[CONTRIBUTING.md](./CONTRIBUTING.md#writing-documentation).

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
  and striking through the rest (`- [ ] ~~item~~`) so a reviewer can tell "not applicable" from "forgot". Its text
  follows [Writing docs](#writing-docs).

## Agent skills

### Issue tracker

Before creating, reading, triaging or finishing a spec or ticket (markdown under `.scratch/`), read
`docs/agents/issue-tracker.md`.

### Workflow

`/to-spec` → `/to-tickets` → `/triage` → `/implement` (or `/implement-spec` when several tickets are unblocked) →
`/code-review`, from the `mattpocock-skills` plugin; `/grill-with-docs` first for non-trivial work. Step table and
install command: [CONTRIBUTING.md](./CONTRIBUTING.md#planning-workflow-claude-code).

### Triage labels

`/to-spec` and `/to-tickets` output is already `ready-for-agent`; run `/triage` on anything else (a bug, a rough idea, a
ticket with no `Status:`) before any code. Role names are in `docs/agents/issue-tracker.md`.

### Domain docs

Before using the domain glossary (`GLOSSARY.md`) or ADRs (`docs/adr/`), read `docs/agents/domain.md`.
