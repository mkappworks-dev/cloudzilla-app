# CI job model: services, outputs, defaults, permissions and a dependency cache

Created: 2026-12-24
Category: enhancement
Status: ready-for-agent

Stream 02 of v0.11.0 in the [roadmap](../../docs/roadmap/README.md)
([stream 02](../../docs/roadmap/streams/02-ci-job-model.md)). Docs to read first: [ci](../../docs/ci.md),
[ADR 0003](../../docs/adr/0003-workflow-code-runs-only-on-runners-in-containers.md),
[ADR 0004](../../docs/adr/0004-workflow-format-is-a-github-actions-subset.md), [storage](../../docs/storage.md),
[access-control](../../docs/access-control.md#token-scopes).

| Branch              | Worktree                       | PR title                                                                         |
| ------------------- | ------------------------------ | -------------------------------------------------------------------------------- |
| `feat/ci-job-model` | `.worktrees/feat+ci-job-model` | `feat(ci): services, job outputs, defaults, permissions and a dependency cache` |

## Problem Statement

A Job is a list of shell Steps in one container, and little else:

- A test suite that needs Postgres or Redis cannot start one: `services` fails the parse.
- A Job cannot hand a value to the Job that needs it. `needs.<id>.result` is all that crosses.
- Every Step in a monorepo Job repeats `working-directory` and `shell`.
- Every Run downloads its dependencies again.
- A Step cannot call the Cloudzilla API without a personal access token in a secret. That token belongs to a person,
  outlives the Job and is readable by every writer.

**What exists today.** Each claimed Job gets a `czj_` token. It is read-only, fetches one repository over git, posts
that Job's logs and artifacts, and dies when the Job leaves `running`. Only the runner process holds it. Steps never
see it, so there is no token for `permissions` to describe.

## Solution

Accept `services`, `outputs`, `defaults` and `permissions` with GitHub's meaning, and add a Job-level `cache:` list.
Each Job gets a second credential, the **Workflow token**, which its Steps can read and `permissions` limits. The `czj_`
token stays private to the runner.

Every key used here fails the parse today, so no Workflow that parses now changes behaviour.

## User Stories

1. As a workflow author, I want a Postgres service on my Job, so that integration tests reach it at `postgres:5432`.
2. As a workflow author, I want Steps to start only when the service is healthy, so that tests don't race it.
3. As a workflow author, I want to pull a service image from a private registry with a secret.
4. As a runner operator, I want services held to the same container limits as Jobs, and to choose myself whether to
   relax that.
5. As a runner operator, I want no service container, volume or private image left behind after a cancel or a crash.
6. As a workflow author, I want a Step to write `version=1.2` and a later Job to read
   `needs.build.outputs.version`, in its `env` and its `if`.
7. As a maintainer, I want an output that contains a secret to be dropped, so that it is not stored in clear.
8. As a monorepo maintainer, I want to set the shell and working directory once per Workflow or Job.
9. As a workflow author, I want a Step to comment on a pull request, push a tag or upload a package without a personal
   access token.
10. As a maintainer, I want a Job's token to read only code and packages unless the Workflow asks for more.
11. As a maintainer, I want a fork pull request's Job never to write to my repository, whatever its Workflow says.
12. As a reader, I want to see that a Job did something, not that the person who pushed did.
13. As a workflow author, I want `go.sum` to decide when my module cache is rebuilt.
14. As a maintainer, I want a fork Run to have no way to read or change my caches.
15. As a repository admin, I want to see how much the caches use and delete a bad one.
16. As an operator, I want cache storage bounded per repository, and unused caches to expire.
17. As an operator with an old `cz-runner`, I want a Job that needs a newer one to wait and say so, not to run without
    its services.

## Implementation Decisions

### Workflow token

- **Two tokens.** `czj_` stays the runner's: git checkout, logs, artifacts and now caches. Giving it to Steps would let
  workflow code forge its own log and write caches outside the rules below. The Workflow token (prefix `czw_`) is minted
  in the same claim, stored hashed on the Job, and valid only while the Job is `running`. A finished, cancelled or lost
  Job's token stops at once, so its longest life is the Job's timeout.
- **How a Step gets it.** `${{ github.token }}`, or `${{ secrets.GITHUB_TOKEN }}` when no stored secret has that name (a
  stored one keeps winning, since such Workflows parse today). It is never put in a Step's environment by itself, as on
  GitHub. The runner masks the value, and the server masks anything shaped like a `czw_` token, since it keeps only the
  hash. A server-side `if:` cannot read it, like `secrets`.
- **Where it works.** `Authorization: Bearer` on the JSON API, HTTP Basic password for git, LFS and generic packages.
  Never on `/api/runner/*`, `/v2`, HTML pages, or any route the table below does not list.
- `GITHUB_SERVER_URL` and `github.server_url` hold the server's base URL, so a Step can call it.

**It acts as a built-in bot user** (maintainer decision). Migration 186 creates `cloudzilla-actions` the way migration
089 creates the ghost: no password, no verified email, never deletable, left out of user counts, search and lookups by
name, and it takes the next free name if that one is in use. Acting as the triggering user was rejected because a
writer's workflow code would then hold an admin's branch-protection bypass whenever an admin starts it.

- Access comes from a grant in the request context (`internal/jobgrant`, on the pattern of `internal/adminmode`), not
  from a role. `RepoService.CanRead` and `CanWrite` answer for the Job's repository only, `CanWrite` only on a route
  the token's permission admits for writing. `CanManage` and `IsOwner` are always false.
- Branch protection therefore applies in full: no admin bypass, and no place on a push or merge allow list.
- The bot gets no notifications and no email. Rate limits count per Job, so one repository cannot spend another's.
- **No loops.** A push, tag or pull request made with the token starts no Runs. `workflow_dispatch` does, as on GitHub.
  Webhooks fire as usual.
- It cannot approve a pull request or request changes (comment reviews are allowed), and cannot approve a waiting fork
  Run.
- A git push with it may not add, change or remove files under `.cloudzilla/workflows/`. Without this, one compromised
  third-party action (stream 08) could make itself permanent. A branch that already exists is compared with its old
  tip, and a new one with the Job's own commit. It cannot merge a pull request that changes them either (maintainer
  decision), nor turn on auto-merge, which would run after its Job. A tag made through the API follows the push rule, and the token
  dispatches a branch or a tag only, never a commit or a pull request's head, which may hold a fork's code.

### `permissions`

- On the Workflow or on a Job: a mapping of names to `read`, `write` or `none`, or `read-all`, `write-all` or `{}`. A
  Job's key replaces the Workflow's. Once the key is present, every name left out is `none`. `write` includes `read`.
- **No key means `contents: read` and `packages: read`** (maintainer decision), GitHub's current default. There is no
  repository setting.

| Name            | `read`                                                                          | `write` adds                                                                       |
| --------------- | ------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------- |
| `contents`      | git fetch, LFS download, commits, contents, compare, branches, tags, releases   | git push, LFS upload, creating and deleting branches and tags, releases and assets |
| `issues`        | issues, their comments, labels, milestones                                      | the same, for writing                                                              |
| `pull-requests` | pull requests, their comments and reviews, stacks                               | opening, editing, commenting and requesting reviewers                              |
| `statuses`      | commit statuses                                                                 | posting one                                                                        |
| `actions`       | Runs, logs and artifact lists                                                   | dispatch, cancel and re-run                                                        |
| `packages`      | downloading generic files                                                       | uploading and deleting them                                                        |

- Anything that moves a branch through a pull request (merge, update branch, restack, resolve conflicts,
  apply a suggestion, delete or restore the head branch) needs both `contents: write` and `pull-requests: write`.
- `GET /api/repos/{owner}/{repo}` needs no name. Every other route is closed: settings, hooks, keys, collaborators,
  branch protection, secrets, discussions, wiki, projects, and other repositories except what anyone may read.
- The table lives beside `acceptedScopes` in `internal/middleware`, closed by default: a new API route is closed to the
  token until someone lists it.
- `packages` covers **generic files only** (maintainer decision). Container images keep using a personal access token
  in a secret, and `docs/ci.md` says so.
- Any other GitHub name (`checks`, `deployments`, `security-events`, `id-token`, …) fails the parse as "not supported".
- The Job's log opens with the permissions its token has.

**Designed for later streams.** The effective set is worked out once, at Run creation, by a function that starts from
what the Workflow asked for and applies ceilings that can only lower it, and is stored on the Job.

- **08 (`uses:`)**: a reusable Workflow is called with the caller's set as a ceiling, so a called file cannot raise its
  own access. The token reaches code only through an expression, so 08 decides whether an action's inputs may default
  to `github.token`; nothing here hands it over implicitly.
- **09 (environments)**: adds `deployments` as one row of the table. An environment controls secrets and waiting, and
  never raises permissions.
- **26 (code scanning)**: adds `security-events` as one row.

**Fork Runs.** The ceiling is `read` for every name, whatever the Workflow says. The token points at the base
repository, and each request also checks that the pull request's author can still read it, so approving a fork Run
never shows a private repository to someone who lost access. It cannot push to the fork either.

### `services`

- `jobs.<id>.services.<name>` takes `image`, `env`, `credentials` (`username`, `password`) and `options`. At most 5 per
  Job. `<name>` is the host name Steps use, so it must be a valid one: letters, digits, `-` and `_`, up to 63.
- `options` accepts only Docker's health flags (`--health-cmd`, `--health-interval`, `--health-timeout`,
  `--health-retries`, `--health-start-period`), which the parser turns into fields. Any other flag fails the parse:
  a free string would let a Workflow pass `--privileged`. Expressions are not allowed in it.
- `ports` fails with its own message ("Steps reach this service at `postgres:5432`; ports are not mapped"). On GitHub it
  makes `localhost:5432` work, which it cannot do here, and ignoring it would leave the author with a refused
  connection. `volumes` is rejected.
- `env` and `credentials` take expressions, resolved on the runner. `image` must pass the runner's `allowed_images`.
- **Network.** Services join the Job's own `cz-job-<id>` network under their name. Nothing is published on the host.
- **Limits** (maintainer decision). A service gets the Job container's hardening: uid 1000, no capabilities, no new
  privileges, no host mounts. `cz-runner run --service-user=image` lets an operator run services as the image's own user
  with `CHOWN`, `DAC_OVERRIDE`, `FOWNER`, `SETGID` and `SETUID`, and nothing else loosened. `--service-cpus` (1) and
  `--service-memory` (1g) apply to each service on top of the Job's own limits. Tested on 2026-12-24 with Docker 29:

  | Image                                | Default | `--service-user=image` |
  | ------------------------------------ | ------- | ---------------------- |
  | `postgres:18`, `postgres:18-alpine`  | starts  | starts                 |
  | `redis:8-alpine`                     | starts  | starts                 |
  | `mysql:8.4`                          | starts  | starts                 |
  | `rabbitmq:4-alpine`                  | starts  | starts                 |
  | `mongo:8`                            | fails   | starts                 |

- **Health.** Services start before the checkout. Before the first Step, the runner waits for each service that has a
  health check (from `options` or the image) to be `healthy`, for at most 5 minutes and inside the Job's timeout. One
  without a health check counts as ready while it is running. A service that exits or stays unhealthy fails the Job with
  its name and its last 50 log lines. When a Step fails, the last 100 lines of each service are added to the Job's log.
  All of it is masked.
- **Service `env`** goes to Docker through a `0600` env file, not arguments that `ps` shows. That format cannot hold a
  newline, so a value with one fails the Job with a message.
- **Private images.** The runner writes the credentials to a throwaway Docker config directory, pulls, and deletes it,
  so nothing lands in the operator's `~/.docker`. Empty credentials fail the Job and say that a fork Run gets no
  secrets. An image pulled this way is removed when the Job ends unless the host had that same image before, because a
  later Job of another repository could otherwise run it without credentials. A tag that the pull moved counts as new.
  Its name is recorded beside the runner's config first, so a crashed runner's next sweep removes it.
- **Cleanup.** Every container carries the `cz.runner` and `cz.job` labels. Success, failure, timeout, cancel and
  `SIGTERM` all remove the Job's containers by label with their anonymous volumes, then the volume and the network.
  After a `kill -9` the sweep does the same at the next start and every 10 minutes. It must recognise the held Job's
  service containers and leave them alone. When the runner host is gone for good, the server fails the Job as
  "runner lost" after 60 s, as today, and the leftovers are the operator's.

### Job `outputs`

- A Step gets `id`, unique in its Job, and `GITHUB_OUTPUT`: a file that takes `name=value` lines and GitHub's
  `name<<DELIMITER` form. Later Steps read `steps.<id>.outputs.<name>`.
- `jobs.<id>.outputs` maps names to expressions. The runner evaluates them after the last Step, also when the Job
  failed, and sends them with the result. A cancelled or lost Job has none.
- A Job that needs it reads `needs.<id>.outputs.<name>` in `if:`, `env`, `services` and Steps. A re-run of failed Jobs
  reads the outputs of the attempt that passed.
- `steps.<id>` must name an earlier Step, and `needs.<id>.outputs.<name>` a declared output of a Job in `needs`.
  Otherwise the parse fails with the line. GitHub gives an empty string.
- **Matrix.** The combinations share one set. The last to finish wins, and an empty value never replaces a set one, as
  on GitHub.
- **Secrets.** An output whose value contains a masked value is dropped, with a line in the log. The server checks again
  before it stores.
- At most 1 MiB of outputs per Job, and no NUL byte. Over that, the Job fails with a message.
- `docs/ci.md` extends the "pass it through `env`" advice to outputs, which can carry script injection like any input.

### `defaults`

- `defaults.run.shell` and `defaults.run.working-directory` on the Workflow and on a Job. The Step wins, then the Job,
  then the Workflow, key by key. The parser writes the result into each Step, so nothing after it changes.
- `working-directory` starts to resolve expressions. Today `${{ matrix.dir }}` parses there and is then used literally,
  against what `docs/ci.md` says.

### Dependency cache

```yaml
jobs:
  test:
    runs-on: linux
    cache:
      - key: go-${{ hashFiles('go.sum') }}
        path: ~/go/pkg/mod
        restore-keys: go-
```

- **Syntax** (maintainer decision). A Job-level list, at most 5 entries, with `actions/cache`'s names: `key`, `path` and
  `restore-keys` (each of the last two a string, a multi-line string or a list). It is the second documented departure
  from GitHub's format, after `artifacts:`, for the same reason.
- `hashFiles('pattern', …)` works only in `key` and `restore-keys`. It hashes the matching files of the checkout, in
  path order, with the existing glob syntax. No match gives an empty string, as on GitHub.
- `path` is relative to the checkout, or starts with `~/` for the Job's home. It may not leave the workspace, and globs
  are rejected.
- **Restore** runs after the checkout, before the first Step. The exact `key` wins. Otherwise each restore key matches as
  a prefix, newest first. **Save** runs after the Steps, only if the Job passed and the exact key was not restored. A
  saved cache never changes: the first save of a key wins.
- The archive is a gzipped tar made on the runner host. It is unpacked inside the container as the Job's user, so a link
  or a hostile path in it reaches nothing outside. An image without `tar` logs a warning and counts as a miss.
- **A cache problem never fails a Job.** It is a line in the log.
- The runner adds its CPU architecture and the path list to what identifies a cache, so an arm64 cache never lands in an
  amd64 Job.

**Who sees which cache.** The server decides from the Run. The runner sends keys and never a scope.

| Run                                      | Saves to             | Restores from                                   |
| ---------------------------------------- | -------------------- | ----------------------------------------------- |
| Push or dispatch on a branch or tag      | that ref             | that ref, then the default branch               |
| Schedule (stream 01)                     | the default branch   | the default branch                              |
| Pull request from the same repository    | the pull request     | the pull request, its base, the default branch  |
| **Fork pull request, approved or not**   | **nothing**          | **nothing** (maintainer decision)               |

A branch cannot write the default branch's caches, so an unreviewed push cannot plant files in a build of `main`. For a
fork Run the server refuses both calls from `workflow_runs.no_secrets`, whatever the runner asks. A re-run and an
approval change nothing. Nobody can download a cache from the web or the API.

**Limits** (maintainer decision for the repository cap):

| Key                          | Default | Meaning                                                                       |
| ---------------------------- | ------- | ----------------------------------------------------------------------------- |
| `ci.max_cache_bytes`         | 1 GiB   | One cache, compressed. A larger one is not saved                              |
| `ci.max_cache_bytes_per_repo`| 5 GiB   | All of a repository's caches. `0` turns caching off                           |
| `ci.cache_retention`         | `168h`  | A cache not restored for this long is deleted                                 |

- A save that passes the repository cap deletes the least recently used caches until it fits. Eviction and insert run
  under one per-repository lock, so parallel saves cannot pass the cap together.
- Caches do not count toward `quota.*`, as artifacts don't today.
- **Storage.** Objects at `ci/cache/repo/<repo id>/<token>.tar.gz` through the `Backend`, and a `ci_caches` table
  (migration 187) with repository, scope, key, version hash, size, SHA-256 and last use, unique on the first four. The
  object is written before its row, and rows go before objects, as for artifacts. The hourly CI sweep expires them.
  Purging a repository deletes them.
- **UI.** Settings, CI/CD gets a **Caches** card: use against the cap, the caches with branch, size and last use,
  Delete on each and Delete all. `CanManage`, like the rest of that page.

### Runner protocol

- An old `cz-runner` would ignore new `JobSpec` fields and run a Job without its services. The claim request therefore
  carries a protocol number (absent is 0). A Job that uses `services`, `cache`, `outputs`, a Step `id`, `permissions`
  or the token is stored with the number it needs, and the claim skips it for older runners. The Run page says that the
  Job needs a newer `cz-runner`, where it names a missing label today.
- New per-Job calls, with the `czj_` token: `POST /api/runner/jobs/{id}/cache/restore` and
  `POST /api/runner/jobs/{id}/cache`.

### Docs

`docs/ci.md` (supported and rejected keys, the token, services, outputs, defaults, cache, runner flags, limits,
troubleshooting, the packages recipe), `access-control.md` (the token and its routes), `storage.md`,
`configuration.md`, `api-reference.md`, `package-registry.md` where it says CI gets no token, `GLOSSARY.md` (Service,
Output, Workflow token, Cache), `cache:` added to the departures in ADR 0004, and a new ADR 0013 for the
Workflow token's identity and permissions.

## Decisions (maintainer, 2026-12-24)

1. The Workflow token acts as a built-in bot user, not as the user who triggered the Run.
2. With no `permissions` key it has `contents: read` and `packages: read`.
3. Fork Runs get no cache at all.
4. Services get the Job container's hardening. A runner flag relaxes it per host.
5. The cache is a Job-level `cache:` list.
6. 5 GiB of caches per repository, 1 GiB each, 7 days unused, outside the owner's quota.
7. `packages` covers generic files. Container images are a follow-up.
8. The Workflow token cannot merge a pull request that changes Workflow files.

## Testing Decisions

- **Parser**: tables for every new key and each error with its line, in the package's existing style.
- **Token**: a table over the whole API router: every registered route is either in the permission table or refused.
  Through the real router: each permission at `none`, `read` and `write`; another private repository is `404`; a
  finished Job's token is `401`; a push starts no Run; a push that touches a Workflow file is refused; a protected
  branch refuses the bot although an admin started the Run; a fork Run with `write-all` cannot write, and cannot read a
  private base its author lost.
- **Cache**: a fork Run can neither restore nor save, before and after approval and on a re-run. A sibling branch's
  cache is a miss. Eviction order, two parallel saves at the cap, expiry, purge.
- **Runner**: the stub `docker` binary, as in `job_test.go`: exact flags for a service under both user modes, no secret
  in any argument, cleanup on failure, cancel and timeout, and a sweep that spares the held Job's services.
- **Output file and cache archive**: unit tests, with malformed files, links and `..` paths.
- **Real Docker, once, by hand**: Postgres and Redis with health checks, a private image from a local registry, cancel,
  `kill -9` then sweep, outputs across a matrix, a cache miss then hit. Evidence goes in the PR.
- **UI**: router page checks, and mock and real page in both themes at 1440, 820 and 390.

## Out of Scope

- `uses:`, `environment`, `id-token`, and the permissions later streams add.
- Container registry access with the Workflow token.
- `container` as a mapping (credentials or env for the Job's own container), service `ports`, `volumes` and `command`.
- `GITHUB_ENV`, `GITHUB_PATH`, `GITHUB_STEP_SUMMARY`, `continue-on-error`, `steps.<id>.outcome`, `fromJSON` and a
  dynamic matrix.
- A repository setting for default permissions, and per-owner cache quotas.
- A JSON API or `cz` command for caches.

## Tickets

| Ticket                                             | Covers                                                          | Blocked by         |
| -------------------------------------------------- | --------------------------------------------------------------- | ------------------ |
| [01](./issues/01-workflow-token.md)                | Bot user, `czw_` token, grants, permission table                | —                  |
| [02](./issues/02-cache-storage.md)                 | `ci_caches`, runner calls, scopes, eviction, expiry             | —                  |
| [03](./issues/03-cache-settings-card.md)           | Caches card and its mock                                        | 02                 |
| [04](./issues/04-runner-services.md)               | Service containers, private pulls, cleanup and sweep in `cz-runner` | —              |
| [05](./issues/05-runner-outputs-and-cache.md)      | Output file parser, `hashFiles`, cache archive in `cz-runner`   | 02                 |
| [06](./issues/06-defaults.md)                      | `defaults`, expressions in `working-directory`                  | stream 01 merged   |
| [07](./issues/07-permissions.md)                   | `permissions`, minting, fork ceiling, runner protocol number    | 01, stream 01 merged |
| [08](./issues/08-services.md)                      | `services` from the Workflow file to the runner                 | 04, 07             |
| [09](./issues/09-outputs.md)                       | Step `id`, Job `outputs`, `needs` and `steps` contexts          | 05, 07             |
| [10](./issues/10-cache-key.md)                     | `cache:` from the Workflow file to the runner                   | 05, 07             |
| [11](./issues/11-docs-and-end-to-end.md)           | ADRs, glossary, full doc pass, real Docker run, roadmap         | 03, 06, 08, 09, 10 |

01 to 05 stay out of the files stream 01 edits (`workflow.go`, `workflow_run_create.go`, the `JobSpec` struct,
`docs/ci.md`). 06 to 11 wait for it to merge.

## Comments
