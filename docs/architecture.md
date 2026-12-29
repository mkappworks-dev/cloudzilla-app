# Architecture

One `server` binary serves the web UI, the JSON API, and git over HTTP and SSH. Git transport is pure Go (go-git), so no
`git` binary is needed.

```mermaid
graph LR
    Browser["Browser"] -->|HTTP| HTTP
    Git["git / cz CLI"] -->|HTTP| HTTP
    Git -->|SSH| SSH
    Runner["cz-runner"] -->|runner API| HTTP

    subgraph Server["server binary"]
        HTTP["HTTP :8080<br/>chi router"]
        SSH["SSH :2222<br/>gliderlabs/ssh"]
        Handler["Handlers"]
        Service["Services"]
        Store["Stores"]
        View["Templ views"]
        HTTP --> Handler
        SSH --> Handler
        Handler --> Service
        Handler --> View
        Service --> Store
    end

    Store --> PG[("PostgreSQL")]
    Service --> Repos[("Bare git repos<br/>on disk")]
    Service --> Objects[("Object storage<br/>disk or S3")]
```

## Layers

| Layer    | Package             | Does                                                                          |
| -------- | ------------------- | ----------------------------------------------------------------------------- |
| Handlers | `internal/handler/` | Parse the request, call services, render a page, fragment or JSON             |
| Services | `internal/service/` | Business rules and permission checks; the only callers of stores              |
| Stores   | `internal/store/`   | Raw SQL over `database/sql`, one store per table group                        |
| Views    | `internal/view/`    | Templ pages, HTMX fragments and the layout; Tailwind classes, Alpine.js state |

Handlers never call stores directly. The rules for adding a feature across the layers are in
[CLAUDE.md](../CLAUDE.md#adding-a-feature).

## Data

- **PostgreSQL** holds everything but git content and large files. Migrations are embedded SQL files in
  `internal/db/migrations/`.
- **Bare repositories** live under `git.repos_root` as `<owner>/<repo>.git`, plus `<repo>.wiki.git` for wikis.
- **Object storage** keeps uploads, avatars, CI logs and artifacts, packages and LFS objects on local disk or S3; see
  [storage](./storage.md).

## Binaries

| Command               | Role                                                                                       |
| --------------------- | ------------------------------------------------------------------------------------------ |
| `cmd/server`          | The forge: HTTP, SSH, background jobs, embedded frontend                                   |
| `cmd/cz-admin`        | Operator CLI: migrate, seed, backup and restore, gc, storage moves                         |
| `cmd/cz`              | Remote client: repositories, issues, pull requests, Stacks, Runs, releases, registry login |
| `cmd/cz-runner`       | Claims CI jobs from the server and runs each step in a Docker container                    |
| `cmd/gen-code-themes` | Generates the code-highlighting stylesheet the server embeds                               |

## Project structure

```
cmd/
  server/
    frontend/            # embedded: htmx.min.js, alpine.min.js, static/ (main.css, page scripts, favicon)
  cz/  cz-admin/  cz-runner/  gen-code-themes/
internal/
  handler/  service/  store/  model/     # the layers and their data structs
  view/                                  # layout/, pages/, fragments/, components/
  router/  middleware/                   # chi routes; auth, setup check, CSRF, rate limits, IP allowlist
  db/                                    # connection and embedded migrations
  config/                                # viper config and CZ_* env vars
  ssh/  gittransport/  gitref/  gitgc/   # git over SSH and HTTP, ref updates, pruning
      ci/  jobgrant/                          # workflow/, runnerapi/, runner/ (cz-runner's engine), logmask/; job tokens
  cli/                                   # the cz client's commands
  storage/  backup/  avatar/  attachment/
  symbols/                               # names in source files, for code navigation
  markdown/  highlight/  codeurl/  textmerge/  listquery/  commitquery/  glob/
  secretscan/  secretbox/  metrics/  adminmode/  concurrency/
  assets/  devreload/                    # content-hashed asset serving; dev-only browser reload
  seed/  testutil/
tailwind/                                # Tailwind v4 entry: theme tokens and sources
mockups/                                 # standing HTML mocks of the shipped pages
docs/                                    # feature and subsystem docs
```
