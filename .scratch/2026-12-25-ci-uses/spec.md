# CI: `uses:` for actions and reusable workflows

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent

Stream 03 of v0.11.0 in the [roadmap](../../docs/roadmap/README.md)
([stream 03](../../docs/roadmap/streams/03-ci-uses.md)). Docs to read first: [ci](../../docs/ci.md),
[ADR 0015](../../docs/adr/0015-actions-are-resolved-by-the-server-and-the-job-is-the-boundary.md),
[ADR 0013](../../docs/adr/0013-the-workflow-token-acts-as-a-bot-with-a-closed-permission-table.md),
[ADR 0003](../../docs/adr/0003-workflow-code-runs-only-on-runners-in-containers.md),
[repo-import](../../docs/repo-import.md) (SSRF guard).

| Branch         | Worktree                  | PR title                                            |
| -------------- | ------------------------- | --------------------------------------------------- |
| `feat/ci-uses` | `.worktrees/feat+ci-uses` | `feat(ci): uses for actions and reusable workflows` |

Re-checked against stream 04 (#486, `13a33174`) on 2026-12-25: migrations start at 194, the runner protocol becomes 3,
and the ADR is 0015.

## Problem Statement

Every Workflow spells out every Step. Ten repositories that build the same way hold ten copies of the same script, and
a fix is ten commits. `uses` and `workflow_call` fail the parse, so nothing can be shared inside a repository, between
repositories, or from another host.

Sharing means running code the caller did not write, next to the caller's secrets. A tag can move after the caller read
the code. A bare name copied from a GitHub workflow can be registered here by anyone.

## Solution

- `uses:` on a Step runs a **composite action**: a named list of shell Steps with inputs and outputs, from the same
  repository, another repository on this Instance, or an outside source the operator allowed.
- `uses:` on a Job runs a **reusable Workflow** (`on: workflow_call`) as Jobs of the caller's Run, with inputs, secrets
  and outputs.

The server resolves everything to commits when it creates the Run. `uses` and `workflow_call` fail the parse today, so
no Workflow that parses now changes behaviour.

## User Stories

1. As a maintainer, I want to put shared Steps in `.cloudzilla/actions/setup/`, so that my Workflows call them.
2. As a platform team, I want one repository of actions and Workflows that our other repositories use by tag.
3. As a workflow author, I want a called Workflow to give its version back as an output.
4. As an operator, I want nothing outside my Instance to run until I allow its source.
5. As a maintainer, I want an action of another owner pinned to a commit, so that a moved tag cannot reach my secrets.
6. As a maintainer who pastes a GitHub workflow, I want `actions/checkout@v4` to fail with an explanation, not to run
   whatever someone here registered under that name.
7. As a maintainer, I want a called Workflow to see only the secrets I hand it.
8. As the owner of a private repository, I want nobody to use its actions until I allow it.
9. As an approver of a fork's Run, I want to see every action it uses, and which ones the pull request changes.
10. As a maintainer, I want a re-run to run the same code, unless access to it was withdrawn.
11. As a reader of a Run, I want to see which commit each action came from.
12. As an operator with an old `cz-runner`, I want a Job that uses an action to wait and say so.

## Security model

**The boundary is the Job.** All Steps of a Job share a container and a user. An action can leave a process running
that reads a later Step's environment, and it can write to directories the Job caches. What an action is *handed* is
controlled; what it can *take* from the rest of its Job is not. The docs tell authors to run an action they don't trust
in a Job without secrets.

A called Workflow gets Jobs of its own, so its limits are real: the server decides which secrets those Jobs receive.

## Implementation Decisions

### What `uses:` accepts

| Form                                            | Means                                                          |
| ----------------------------------------------- | -------------------------------------------------------------- |
| `./.cloudzilla/actions/<name>`                  | An action of the same repository and commit as this file       |
| `./.cloudzilla/workflows/<file>`                | A Workflow of the same repository and commit                   |
| `owner/repo@ref`, `owner/repo/<dir>@ref`        | An action in a repository on this Instance                     |
| `owner/repo/.cloudzilla/workflows/<file>@ref`   | A Workflow in a repository on this Instance                    |
| `https://host/org/repo[/<dir>]@<sha>`           | An action from an allowed outside source                       |
| `https://host/org/repo/<dir>/<file>.yml@<sha>`  | A Workflow from one, in `.cloudzilla/` or `.github/workflows/` |

- On a Step it must be an action, on a Job a Workflow. `docker://` fails the parse.
- The value is a literal. An expression in `uses` fails the parse, so the code a Run uses never depends on an input.
- An action's directory holds `action.yml` or `action.yaml`. An action of another repository may be in any directory of
  it, the root included. Symlinks are not followed.
- An outside address has exactly two segments before the directory, takes no user info, query or fragment, and may not
  be this Instance's own address: the message says to write `owner/repo`.
- **Names follow the file they are in.** In a file fetched from outside, a bare name means the host that file came
  from, and `./` means its own repository and commit. GitHub reads `./` in an action from the caller's checkout; the
  docs list the difference. An outside file cannot name a repository of this Instance.
- A name that was renamed resolves through `repo_aliases`, and ownership is that of the repository found.

### Pinning

| The source belongs to                 | Accepted `ref`            |
| ------------------------------------- | ------------------------- |
| The same repository (`./`)            | None; the commit is fixed |
| The owner of the Run's repository     | Branch, tag or full SHA   |
| Another owner here, or outside        | Full 40-character SHA     |

- "Owner" is always compared with the **Run's** repository, at every level. An action of another owner that itself
  names a tag therefore fails, and so a pin cannot be undone one level down.
- **In a Job with an `environment`, everything is fixed to a commit**: `./` or a full SHA for its actions at every level
  and for every Workflow in the chain that leads to it, the Run's own repository included. Otherwise the Run fails and
  names the reference to pin. The environment's branch rule checks the Run's ref and not where called code came from,
  so whoever can move a tag in a sibling repository could read the environment's secrets. It covers environments
  without rules too, since rules are read later.
- A SHA must be reachable from a branch or tag of the repository it names. A host, this one included, can also serve
  the commits of forks and pull requests under the parent's name.
- When a branch and a tag share a name, the branch wins, as in a dispatch: both use `ResolveBranchOrTag`. A ref of 40
  hexadecimal characters is always a commit.
- A tag of another owner fails with a message that asks for the full SHA. For `actions/…` and other bare names that
  don't exist here, it also says that a bare name means this Instance.

### Outside sources

- `ci.allowed_action_sources` is a list of `host/org/repo`, `host/org/*` or `host/*`, matched without case. **It is
  empty by default.** A malformed entry stops the server at startup. It is operator config, not a page.
- The list is checked for each source at every level.
- HTTPS only, public repositories only: no credentials are stored or sent.
- The fetch uses the import client: address guard, no proxy, capped ref advertisement and error body. Here the guard is
  always on, whatever `import.allow_local_networks` says, and redirects are refused, because one could leave the
  allowlist.
- Limits: `ci.max_action_bytes` for the download and again for the unpacked tree, 2 minutes for everything one Run
  fetches, and 3 fetches at once on a server.
- The server reads the ref advertisement first. A SHA that is a branch or tag tip is fetched at depth 1. Any other
  needs the branches and tags with their history to prove it is reachable, inside the same size limit. The error says
  so when the limit is what stopped it.
- The tree is read from git objects and never written out as files. A name that is empty, `.`, `..`, `.git` or
  duplicated, or holds a `/` or NUL, refuses the source. Submodules and LFS objects are left out.
- **Storage.** `ci/actions/<sha256 of host/org/repo>/<sha>.tar.gz` through the `Backend`, with a `ci_action_sources`
  row (host, path, SHA, size, last use). Object before row, and row before object on delete, as for caches. The copy is
  shared by the Instance, which is safe because every source is public. The hourly CI sweep deletes those unused for
  `ci.action_retention`.

| Key                         | Default  | Meaning                                                  |
| --------------------------- | -------- | -------------------------------------------------------- |
| `ci.allowed_action_sources` | empty    | Outside repositories that `uses:` may name               |
| `ci.max_action_bytes`       | 50 MiB   | One source, as downloaded and as unpacked                |
| `ci.action_retention`       | `720h`   | An outside source no Run used for this long is deleted   |

The limit on the unpacked tree applies to repositories on this Instance too.

### Private repositories on this Instance

A private source works only when all of these hold:

- the source and the Run's repository have the same owner, and the Run's repository is private too, since the log shows
  the action's scripts;
- an admin of the source turned on "Other private repositories of this owner may use its actions and workflows" under
  Settings, CI/CD (off by default, `CanManage`, written to the audit log);
- for a fork Run, the pull request's author can read the source.

Otherwise it is "not found", worded as for a repository that does not exist. The source needs no CI of its own: a
repository with CI off, or an archived one, can still be used.

### Composite actions

```yaml
# .cloudzilla/actions/setup/action.yml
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

- **Keys.** `name`, `description`, `author` and `branding` (the last two accepted and unused), `inputs` (`description`,
  `required`, `default`), `outputs` (`description`, `value`), `runs` (`using`, `steps`). An inner Step takes `id`,
  `name`, `run`, `shell` (required with `run`), `env`, `if`, `working-directory`, `uses` and `with`. Anything else fails
  with the action's file and line. `using: node*` and `using: docker` say that only composite actions run.
- **The calling Step** takes `id`, `name`, `uses`, `with`, `env`, `if` and `timeout-minutes`, which covers the whole
  call. With `run`, `shell` or `working-directory` it fails. `defaults.run` does not reach into an action.
- **Inputs** are strings. An unknown name in `with`, and a required input that is not given, fail the Run before it
  starts; GitHub lets both pass.
- **Contexts inside**: `inputs`, `steps` (this action's own), `github` without `token`, and `env`. `secrets.*`,
  `github.token`, `matrix`, `needs` and `hashFiles` fail the parse, in an input's `default` too. The caller's `with` can
  hold all that a Step's `env` can.
- `GITHUB_ACTION_PATH` and `github.action_path` hold the action's directory. `working-directory` is relative to the
  checkout, as in any Step.
- **Expansion.** The server replaces the calling Step with the inner ones, in order, and keeps the calls as frames:
  parent, `if`, `with`, `env`, `outputs`, timeout. The runner works a frame out when it reaches it, because `with` can
  read an earlier Step's output. When the call's `if` is false, all its Steps are skipped. `steps.<id>.outputs.<name>`
  of the calling Step reads the action's `outputs`, and the parser checks that name against the action.
- A value that comes from `with` or an output is never evaluated a second time as an expression.
- Outputs and the log are masked as for any Step.

### `GITHUB_PATH`

Each Step gets a file at `$GITHUB_PATH`. Every line is an absolute directory, put in front of `PATH` for the later
Steps of the Job, the last line first. A relative path, a `:` or a NUL fails the Step. It works in ordinary Steps too.

`GITHUB_ENV` stays unset, so a script that writes to it fails. A value with a line break in such a file could set
`LD_PRELOAD` for the next Step. The docs point to outputs.

### Files on the runner

- The runner gets the files through one new call, with the per-job token and for that Job only:
  `POST /api/runner/jobs/{id}/actions/{index}`, a gzipped tar of the source's whole tree at the stored SHA. The runner
  names an index of its own Job, never a repository.
- The runner streams it into the container at `/workspace/actions/<index>` before the first Step and never unpacks it
  on the host. It keeps nothing after the Job.
- An action of the Run's own commit is used from the checkout, with no download.

### Reusable Workflows

```yaml
jobs:
  release:
    needs: test
    uses: acme/ci/.cloudzilla/workflows/release.yml@v2
    permissions:
      contents: write
    with:
      channel: stable
    secrets:
      deploy-key: ${{ secrets.PROD_DEPLOY_KEY }}
```

- **Keys on the calling Job**: `name`, `uses`, `with`, `secrets`, `needs`, `if`, `strategy`, `permissions`. Any other
  key fails the parse, as on GitHub.
- **`on.workflow_call`** takes `inputs` (`description`, `type`: `string`, `boolean` or `number`, `required`, `default`),
  `secrets` (`description`, `required`) and `outputs` (`description`, `value`). A file can have other triggers as well.
- **`with`** takes `github` (without `token`), `inputs`, `matrix` and `needs`, resolved on the server when the calling
  Job's `needs` are done, and is checked like dispatch inputs. A value that does not fit fails the called Jobs with a
  message per input. `secrets.*` in `with` fails the parse.
- **`outputs`** read `jobs.<id>.outputs.<name>` of the called file. The caller reads them as
  `needs.<calling job>.outputs.<name>`.
- **Context.** `github.*`, the repository, the commit checked out and the Workflow token are the caller's. The called
  file's own `env` and `defaults` apply, and the caller's do not. `concurrency` at the top of a called file fails the
  Run rather than being ignored.
- **How it is stored.** The calling Job is a `workflow_jobs` row that no runner can claim, and its called Jobs point to
  it. Its result is that of its Jobs together, so `needs`, `if`, `fail-fast` and re-runs treat it as one Job. Called
  Jobs without `needs` start when the calling Job's own `needs` and `if` allow.
- **Statuses.** A called Job posts `ci/<calling job> / <called job>`, with matrix values as today, and one more part per
  level. The calling Job posts none. When it is skipped, by `if` or a path filter, each called Job posts `success`.
- Called Jobs use the caller's runners, and can name any label or image the caller's Workflow could.

### Secrets in a called Workflow

- `secrets:` on the calling Job maps a declared name to exactly `${{ secrets.NAME }}`. An undeclared name, and a
  required one left out, fail the Run.
- The server builds the claim of a called Job from the mapping, so the runner never receives a value that was not
  passed. The server still masks all of the repository's values in the log and in outputs.
- At the second level, `secrets.NAME` is the calling *file's* name, so a value goes only as deep as each file passes it.
- `secrets: inherit` passes all of them, and only to a Workflow of the Run's owner. Otherwise the Run fails.
- A called file that reads a name it neither declares nor inherits fails the Run. `secrets.GITHUB_TOKEN` is the Workflow
  token unless the caller mapped or inherited a stored secret of that name.
- **Environment secrets** can't be mapped, as the calling Job has no environment. A called Job that passed the gate gets
  them directly, and they beat a mapped one of the same name. In such a Job a name that is neither declared nor in the
  environment is empty instead of failing the Run, and never falls back to a repository secret that was not passed.
- A fork Run gets none, as today.

### Permissions, caches and environments of a called Workflow

- **Permissions.** The calling Job's effective set is the ceiling (`jobgrant.Effective`). Without a key the called file
  gets that set. When it asks for more, at the top or on a Job, the Run fails before any Job starts and names the
  permission. A fork Run's ceiling of `read` lowers silently, as today, and the comparison ignores it.
- **"Of the Run's owner" covers the whole chain** for caches and environments. A Workflow of the Run's owner that is
  called by one of another owner counts as the other owner's, since that one chose the call and its inputs.
- **Caches.** A Workflow of the Run's owner shares the caller's caches. One of another owner gets a namespace named by
  its repository, which the server adds from the Job's row on restore and on save. Without it, a Job without secrets
  could save files that a Job with secrets restores. Its caches count toward the caller's limit, and the Caches card
  names the source.
- **Environments.** A called Job may name an `environment` only when its Workflow is of the Run's owner. It is the
  caller's environment, with its approvals and protection. The gate resolves the name with the called Workflow's own
  `inputs`, and checks the Run's ref. A calling Job takes no `environment` itself. From any other source the Run fails.

### Resolving a Run

- **What is stored.** `workflow_run_sources`: per Run, each source with the text it was written as, its parent, host,
  repository, path, ref, SHA and YAML. A re-run expands from these rows and the stored Workflow, so it runs the same
  code even after a branch moved.
- **Sources on this Instance, and stored outside copies,** are resolved while the Run is created.
- **An outside source that has to be fetched** makes the Run exist first, `queued` with no Jobs and the note "Fetching
  actions". The fetch runs in the background and outside any transaction, so a slow host never holds a push or the
  repository's Run lock. Then the Jobs are added. A server that stops in between leaves a Run that a sweep fails after
  5 minutes.
- **A failure** ends the Run with no Jobs, its message, and the failing `ci/<workflow file>` status of a parse error.
  **Re-run** on such a Run resolves again.
- **Access is checked again** on a re-run, on approval, when a Job is claimed and when its files are downloaded: the
  allowlist, the private-repository rules and that the source still exists. A Job that fails it ends with a message.
- **Limits**: 4 levels of Workflows with the caller's, 5 levels of actions, 20 different sources in a Run, and the
  existing 50 Jobs and 200 Steps, counted while expanding so that a Run stops at the limit and not after building
  everything. A cycle fails with its chain. YAML in a fetched file has the size and alias limits of a Workflow file.
- **Path filters.** A Workflow skipped by its filter still posts `success` for each called Job, so its sources are
  resolved first. If that fails, nothing is posted and the check stays pending.

### Fork Runs

- Nothing is fetched from outside before a writer approves, unless `.cloudzilla/workflows/` and `.cloudzilla/actions/`
  are identical to the base branch's. Such a Run waits with no Jobs and lists the sources its files name.
- Refs on this Instance are resolved when the Run is created, so what the approver sees is what runs. Outside sources
  are commits already. Those they name in turn are listed after the fetch.
- The approval box lists every action and called Workflow with its source and short SHA, links to the ones on this
  Instance that the viewer may read, and marks those that the pull request changes.
- `SameWorkflowsAsBranch`, which stops a fork from passing a check with an edited path filter, also compares
  `.cloudzilla/actions/`.

### Workflow token

A push, merge or API edit with it may not add, change or remove a file under `.cloudzilla/actions/`, or an `action.yml`
or `action.yaml` anywhere, in addition to `.cloudzilla/workflows/`. The scripts those files call stay writable, as
scripts that a Workflow calls are today.

### Runner protocol

A Job with an action, or one whose scripts name `GITHUB_PATH`, needs protocol 3 (`environment.url` took 2). An older
runner never claims it, and the Run page says that it needs a newer `cz-runner`. A called Workflow's Job needs only what
its own keys need.

### Pages

- **Run page**: called Jobs are grouped under their calling Job, inner Steps carry their action's name, and an
  **Actions and workflows** card lists the sources with SHAs. States: fetching, fetch failed, access withdrawn.
- **Approval box**: the list described under Fork Runs.
- **Review deployment** notice: the sources of the held Jobs with their SHAs, beside the link to the workflow file.
- **Settings, CI/CD**: the switch for other private repositories, shown on a private repository only.

## Decisions (maintainer, 2026-12-25)

1. Composite actions only. Node and container actions are left out.
2. The server fetches, and the runner downloads from the server.
3. A bare name is this Instance. Outside sources need a full address and the operator's allowlist, empty by default.
4. Branch and tag only within one owner; a full, reachable SHA for everything else.
5. Local actions live in `.cloudzilla/actions/`, and the Workflow token cannot change action files.
6. Private sources: same owner, private caller, opt-in by the source's admin.
7. An action gets secrets and the token only through its inputs.
8. A called Workflow gets mapped secrets only; `inherit` within one owner.
9. The caller's permissions are the ceiling, and asking for more fails the Run.
10. Names in an outside file follow that file.
11. The nesting, size and time limits above.
12. `GITHUB_PATH` is added and `GITHUB_ENV` is not.
13. A fork Run fetches nothing before approval, and its approver sees every source.
14. A re-run keeps its commits and checks access again.
15. A called Workflow of another owner has caches of its own.
16. It cannot use an environment.
17. A Job with an environment takes `./` or full SHAs only, along its whole chain (after stream 04 merged).
18. A called Job of the same owner gets the secrets of its environment without a mapping (after stream 04 merged).

## Accepted costs

- Most published GitHub actions are Node and do not run.
- The store of outside sources has no total cap, only a size per source, an allowlist and an age.
- A private repository made public later shows its old logs, which may hold an action's scripts. The docs say so.
- Someone who can read a private caller, but not the source, sees the source's name and its scripts in the log. The
  switch's help text says so.

## Testing Decisions

- **Parser and expansion** (pure, with a fake resolver): each form of `uses`, each rejected key with file and line,
  contexts inside an action, required and unknown inputs, cycles, every limit at and past its value.
- **Pinning**: a table of owner by ref kind by nesting level. A SHA that only a fork or `refs/pull/<n>/head` reaches is
  refused, on this Instance and outside.
- **Private sources**: a table of owner, caller visibility, switch and fork author. A refusal reads the same as a
  missing repository.
- **Fetch** against a local TLS git server through a test-only address exemption: allowlist, private address, redirect,
  size, time, hostile tree names, and a second Run that fetches nothing.
- **Secrets**: the claim of a called Job holds exactly the mapped values, at two levels, and none on a fork Run.
- **Environments**: a tag at each place of the chain fails the Run; another owner's Workflow anywhere in the chain does
  too; environment secrets reach a called Job after the gate only, and an unmapped repository secret never does.
- **Permissions**: a called file that asks for more fails; the ceiling holds at two levels.
- **Access withdrawn** between creation and claim, between claim and download, and before a re-run.
- **Fork Runs**: no request leaves the server before approval; a changed action file defeats the path-filter shortcut.
- **Workflow token**: push, merge and API edit of each guarded path.
- **Caches**: a called Workflow of another owner misses the caller's key, and its save is invisible to the caller.
- **Runner**: the stub `docker`: frames, skipped calls, call timeout, outputs, `GITHUB_PATH`, no secret in an argument.
- **Real Docker, once, by hand**: a local action, one of another repository by tag, a private one, an outside one, and a
  reusable Workflow with a secret and an output. Evidence goes in the PR.
- **UI**: router page checks, and mock and real page in both themes at 1440, 820 and 390.

## Out of Scope

- Node and container actions, `docker://`, `GITHUB_ENV`, `GITHUB_STEP_SUMMARY`, `continue-on-error`, pre and post Steps.
- Private outside sources, sources on a private network, SSH addresses.
- An allowlist per organization or repository, and an admin page for the Instance's.
- Automatic updates of pinned commits (stream 26), a marketplace, and rendering `action.yml` on a repository page.
- An action from a pull request in another repository, for testing it before merge.

## Tickets

| Ticket                                               | Covers                                                          | Blocked by        |
| ---------------------------------------------------- | --------------------------------------------------------------- | ----------------- |
| [01](./issues/01-guard-action-files.md)              | Token ban and fork comparison cover action files                | stream 04 merged  |
| [02](./issues/02-composite-actions-parser.md)        | `uses` on a Step, `action.yml`, expansion into frames           | stream 04 merged  |
| [03](./issues/03-instance-sources.md)                | Resolving on this Instance: pins, reachability, private sources | 02                |
| [04](./issues/04-outside-sources.md)                 | Allowlist, guarded fetch, store and expiry                      | 03                |
| [05](./issues/05-runner-actions.md)                  | Files, frames and `GITHUB_PATH` in `cz-runner`, protocol number | 02                |
| [06](./issues/06-resolving-runs.md)                  | Actions end to end: stored sources, fetching, re-runs, forks    | 01, 03, 04, 05    |
| [07](./issues/07-reusable-workflows.md)              | `workflow_call`: Jobs, inputs, outputs, statuses                | 06                |
| [08](./issues/08-reusable-workflow-access.md)        | Its secrets, permissions, caches and environments               | 07                |
| [09](./issues/09-pages-and-mocks.md)                 | Run page, approval box, mocks                                   | 06, 08            |
| [10](./issues/10-docs-and-end-to-end.md)             | Docs, glossary, real Docker run, roadmap                        | 09                |

`uses` on a Step fails the parse until 06 wires it up, and `uses` on a Job until 08, so no commit in between runs a
called file without its limits.

## Comments
