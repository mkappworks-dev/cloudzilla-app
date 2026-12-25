# CI: deployment environments with protection rules and approvals

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent

Stream 04 of v0.11.0 in the roadmap as regrouped on `tech/roadmap-regroup` (`streams/04-ci-environments.md`; until that
branch merges, main still has the page as `09-ci-environments.md`). Docs to read first: [ci](../../docs/ci.md),
[access-control](../../docs/access-control.md#workflow-token), [notifications](../../docs/notifications.md),
[ADR 0003](../../docs/adr/0003-workflow-code-runs-only-on-runners-in-containers.md),
[ADR 0004](../../docs/adr/0004-workflow-format-is-a-github-actions-subset.md),
[ADR 0013](../../docs/adr/0013-the-workflow-token-acts-as-a-bot-with-a-closed-permission-table.md).

| Branch                 | Worktree                          | PR title                                                                |
| ---------------------- | --------------------------------- | ----------------------------------------------------------------------- |
| `feat/ci-environments` | `.worktrees/feat+ci-environments` | `feat(ci): deployment environments with protection rules and approvals` |

## Problem Statement

- **Every writer can read every secret.** Anyone who can push a branch runs a Workflow of their own with the
  repository's secrets. `docs/ci.md` tells owners to keep production credentials out of Cloudzilla for that reason.
- **Nothing can hold a deployment.** A Job that deploys starts as soon as the Jobs it needs pass. Only a fork pull
  request's Run waits for a person, and it waits as a whole.
- **Nobody can see what is deployed.** The Actions tab lists Runs, not which commit reached production, or who let it.

## Solution

A repository admin creates **environments** under Settings, CI/CD. Each has its own secrets and up to three protection
rules: required reviewers, a wait timer, and the branches and tags that may use it. A Job names one with `environment:`.
The server holds that Job in `waiting` until the rules pass, and only then can a runner claim it and receive the
environment's secrets. The Actions tab gets an Environments view with each environment's deploy history.

`environment` fails the parse today, so no Workflow that parses now changes behaviour.

## User Stories

1. As a repository admin, I want a production credential that only Jobs from `main` can read, so that a writer cannot
   print it from a branch of their own.
2. As a repository admin, I want to name the people and teams who approve a production deployment.
3. As a reviewer, I want to be told when a deployment waits for me, and to see its commit, its workflow file and who
   started it before I decide.
4. As a reviewer, I want to approve or reject with a comment that stays in the history.
5. As a reviewer, I want to approve one Run's deployment without approving the next one.
6. As a repository admin, I want a deployment to wait 30 minutes after staging, so that there is time to stop it.
7. As a writer, I want to cancel a deployment that waits, whether or not I am a reviewer.
8. As a workflow author, I want a dropdown of the repository's environments when I run a Workflow by hand.
9. As a workflow author, I want the environment's name to come from an input or a matrix value.
10. As a workflow author, I want the history to link to the site a Job deployed.
11. As a reader, I want to see which commit is live in each environment, and what was there before.
12. As a maintainer, I want no Workflow token and no fork Run to reach an approval or an environment's secrets.
13. As an operator, I want a deployment that waits for days not to hold a runner or one of the repository's Run slots.

## Implementation Decisions

### The `environment` key

- `jobs.<id>.environment` is a name, or a mapping of `name` (required) and `url`.
- `name` takes expressions with `github`, `inputs`, `matrix`, `needs.<id>.result` and `needs.<id>.outputs.<name>`. The
  server resolves it when the Job's needs are done, after `if`. `env`, `secrets`, `steps`, `github.token` and
  `hashFiles` in it fail the parse.
- A name is letters, digits, `.`, `-` and `_`, starting with a letter or digit, up to 100. Names ignore case, so
  `Production` in a file finds `production`.
- **A name that does not exist, or is empty, fails the Job** ([decision 1](#decisions-maintainer-2026-12-25)).
- `url` takes what a Job's `outputs` take, `steps.<id>.outputs.<name>` included, so the runner resolves it after the
  Steps and sends it with the result. Only `http` and `https` are kept, at most 2 KiB. One that holds a secret is left
  out with a line in the log, as an output is.
- An environment changes no permission of the Workflow token.

### Environments and their settings

- **Tables** (next free number, 189 today): `ci_environments` (repository, name unique by lower case, wait minutes, the
  rules' switches, branch and tag patterns), `ci_environment_reviewers` (a user or a team), and an `environment_id` on
  `ci_secrets`, whose check becomes "exactly one of repository, organization, environment".
- `CanManage` creates, edits and deletes environments and their secrets, like the rest of Settings, CI/CD. Each change
  writes an audit event.
- At most 50 environments per repository and 100 secrets in each. Secret names, sealing and limits are those of
  repository secrets, and values stay write-only.
- An environment cannot be renamed, as on GitHub: a Workflow file names it.
- **Deleting one** cancels its waiting and queued Jobs right after, with the gate sweep as a backstop, deletes its secrets, and keeps the
  history under its name.

### Protection

A Job reaches the gate when its `needs` are finished and its `if` is true, so a skipped Job asks nobody. In order:

1. **Fork Runs are refused.** The Job fails ([decision 7](#decisions-maintainer-2026-12-25)).
2. **Allowed branches and tags.** Two pattern lists, with the syntax of `on.push.branches`. The Run's ref has to match
   the list of its own kind, so a tag named `main` never passes for the branch. A pull request's Run has neither kind
   and never matches, so it can use only an environment without this rule. A ref that is not allowed fails the Job with
   the ref and the environment in the message. The default is [decision 6](#decisions-maintainer-2026-12-25).
3. **Required reviewers.** Up to 6 users and teams; one approval is enough and one rejection fails the Job, as on
   GitHub. A reviewer needs only read access, which is checked at the decision, so a removed collaborator cannot
   approve. A team counts only while it belongs to the organization that owns the repository. The rule is a switch of
   its own: if deleted users empty the list, the environment is closed and not open, as with branch protection's push
   lists.
4. **Wait timer.** 0 to 43,200 minutes (30 days), counted from the moment the Job reaches the gate. Approval does not
   shorten it.

The rules are read when they are applied, not when the Run starts, so tightening an environment covers Jobs that
already wait. A Job that has passed the gate and is queued keeps its pass.

**Who started a Run** matters for self-approval ([decision 2](#decisions-maintainer-2026-12-25)). The Run records everyone who did: the
user who triggered it, each user who re-ran it, and, when a Workflow token dispatched it, the people recorded on the
Run the token belongs to. Otherwise a Workflow could dispatch its own deployment as `cloudzilla-actions` and leave its
author free to approve it.

### Waiting

- **One waiting state.** The Job stays `waiting`, which it already is until its needs are done, and the Run becomes
  `waiting` when some Job is held at a gate and none is queued or running. This is the fork Run's state, released
  through the same path (lock the Run, record, `advance`). Since a fork Run never waits at a gate, `no_secrets` tells
  the two apart: a waiting Run with it needs a writer's approval, any other waits for a deployment.
- `advance` returns early for a fork Run only. **Approve** on the Run page answers "not waiting for approval" for a Run
  that waits at a gate, so a writer cannot use it to pass one.
- A waiting Run holds no runner, does not count against `ci.max_concurrent_runs_per_repo`, and is not a queued Run for
  `ci.max_queued_runs_per_repo` or the 24-hour "no runner" rule.
- **Timer.** The CI worker looks every 15 seconds for gates whose timer has run out and advances their Runs, skipping a
  repository that is archived or has CI off. `SKIP LOCKED` keeps several instances apart.
- **Expiry.** A Job that waits for a decision for 30 days is cancelled as "nobody reviewed it", as on GitHub. Fork Runs
  keep waiting without a limit, as today.
- **Older deployments** that still wait give way to newer ones ([decision 5](#decisions-maintainer-2026-12-25)). `cancel-in-progress`
  also cancels a Run of its group that waits at a gate. An older Run that reaches the gate after a newer one gives way
  too, unless it is a re-run, which is how somebody rolls back.
- The Job's commit status stays `pending` and says "Waiting for review: production", or "Waiting until 14:30 UTC".

### Approvals

- The Run page shows a **Review deployment** notice per environment, with the environment, the Jobs held, the commit,
  the workflow file at that commit, who started the Run, the time left on the timer, a comment box (at most 1,000
  characters), **Approve and deploy** and **Reject**. Someone who may not decide sees whom it waits for.
- **One decision covers one environment in one attempt of a Run** ([decision 4](#decisions-maintainer-2026-12-25)). It is stored in
  `workflow_deployment_reviews` with who, when, the decision and the comment. A re-run is a new attempt and asks again.
- The form names the environment and the attempt it was drawn for. A decision on an attempt that is over is refused, so
  nobody approves a re-run they have not seen.
- **Only a signed-in session decides.** There is no API route, as there is none for approving a fork Run, and the
  service refuses any request that carries a Workflow token. With an API route, a reviewer's personal access token
  stored as a secret would let workflow code approve itself.
- A repository admin who is not a reviewer: [decision 3](#decisions-maintainer-2026-12-25).
- Approving is refused while CI is off or the repository is archived. Rejecting and cancelling are not.
- **Notification** `deployment_review`: to each reviewer, team members included, once per environment and attempt when
  the gate opens, in the inbox and by email under the usual settings. It skips anyone who cannot read the repository,
  and the people who started the Run where they may not approve it.

### Secrets

- `CISecretService.Values` takes the Job's environment: its secrets beat the repository's, which beat the
  organization's. They are read inside the claim, which takes only `queued` Jobs, and a Job with an environment becomes
  `queued` only by passing the gate.
- A Job without `environment` never sees them, whatever its branch. A fork Run gets nothing, at the gate and again at
  the claim, from `no_secrets`.
- A Job whose environment is gone is never claimed, and the sweep cancels it if the deletion did not. It never falls
  back to a repository secret of the same name.
- The server's two backstop maskers (log chunks and the finish request) add the environment's values. The runner masks
  what it is sent and needs no change.
- Any writer can still read the secrets of an environment without rules. The settings page and `docs/ci.md` say so.

### Runner protocol

The gate and the secrets are the server's work, so an older runner runs a Job with `environment` correctly. `url` is
the only part that a runner has to act on: `JobSpec` gets `environment_url` and `FinishRequest` returns it, and an older
runner would drop it silently. **`runnerapi.Protocol` becomes 2, and a Job with a `url` needs 2.** Stream 03 takes the
next number, as this PR merges first.

### The `environment` input type

- `type: environment` on a `workflow_dispatch` input. **Run workflow** draws a dropdown of the repository's
  environments. `options` on it fails the parse. A `default` is checked when the Run is dispatched, since the file
  cannot know which environments exist.
- A value that names no environment is refused under its field. The Run keeps the environment's own spelling.
- The input is only a value. The Job still has to say `environment: ${{ inputs.target }}`, as on GitHub.

### Deploy history

- `/{owner}/{repo}/actions/environments` lists the environments with the commit that is live in each, when and by whom,
  its URL, and what waits. `/{owner}/{repo}/actions/environments/{name}` is one environment's history: commit, ref,
  Run and Job, status, duration, who started it, who approved it and their comment, 20 per page.
- A deployment is a Job that reached a gate. History comes from the Jobs, which are never deleted, so nothing is stored
  twice. The live one is the last that succeeded.
- `CanRead` sees both, as with Runs. Reviewers, rules and secret names stay in settings.
- The Run page shows a Job's environment on the Job graph and in the sidebar, with its URL as an external link
  (`rel="nofollow noopener"`). The Actions list and the pull request **Checks** tab say "Waiting for review" where a
  fork Run says "Approval required".

### Mocks and docs

- Mocks in the same PR: a new `actions_environments.html` and `actions_environment.html`, new states in `actions.html`,
  `actions_run.html`, `pr_checks.html` and `actions_status_icons.html`, the Environments card in
  `repo_settings_ci.html`, `notifications.html`, `index.html`, `COVERAGE.md`.
- `docs/ci.md` (the key, a section on environments, the input type, supported and not supported keys, the security
  model, limits, troubleshooting), `access-control.md`, `notifications.md`, `configuration.md` if a key is added,
  `GLOSSARY.md` (Environment, Deployment; "Approval required" gains its second case), and a new ADR on one waiting
  state and session-only approval. The roadmap page is ticked once `tech/roadmap-regroup` has merged.

## Decisions (maintainer, 2026-12-25)

Each was an open question with a problem, an example and a recommendation. The maintainer took every recommendation.

1. **What happens when a Job names an environment that does not exist?** GitHub creates it on the spot, with no rules.
   Example: a typo, `environment: prodution`, deploys with no review, using the repository's secrets, and a new
   `prodution` environment appears. The same goes for `environment: ${{ inputs.target }}` on a push, where the input is
   empty and GitHub runs the Job with no environment. *Decision:* fail the Job with a message naming the
   environment and where to create it. The cost: a copied GitHub Workflow needs its environments created first.
2. **May the person who started a Run approve its deployment?** Example: Alice is a reviewer of `production`. She pushes
   to `main` and approves her own deployment a minute later. For a solo owner that click is the point of the rule; for a
   team it means no second pair of eyes. *Decision:* a switch per environment, "The person who started a run
   can't approve it", off by default as on GitHub.
3. **May a repository admin deploy without a reviewer?** Example: production is down at 03:00, the fix is on `main` and
   both reviewers are asleep. Without a bypass the admin removes the reviewer rule, deploys and has to remember to put
   it back. *Decision:* a switch per environment, "Allow administrators to bypass", off by default like the one in
   branch protection. It adds a **Deploy without review** button, which also skips the timer, never the branch rule,
   and leaves an audit event and a mark in the history.
4. **Does one approval cover the whole Run, or each Job?** Example: `migrate` and then `deploy` both name `production`.
   On GitHub the reviewer approves `migrate`, and ten minutes later is asked again for `deploy`, with the database
   already migrated. *Decision:* one approval per environment and attempt of a Run. It is the same commit and the
   same workflow file. A re-run asks again.
5. **What happens to older deployments that still wait?** Example: five pushes to `main` on Friday leave five Runs
   waiting. On Monday a reviewer approves the newest and then, clearing the list, an older one: production goes back to
   Friday's code. GitHub allows this unless the Workflow sets `concurrency`. *Decision:* when a newer Run of the
   same Workflow and ref reaches the gate of an environment, the older Jobs still waiting there are cancelled as
   "superseded by run #12". Runs started by hand are left alone, as in the existing rule for queued Runs. It happens at
   the gate and not at the push, so a newer Run whose build fails replaces nothing.
6. **Which branches may use a new environment?** Example: an admin creates `production`, adds `DEPLOY_KEY` and closes
   the page. If every branch is allowed, any writer can push a branch with a Job that says `environment: production` and
   prints the key, so it is no safer than a repository secret. *Decision:* a new environment allows the default
   branch only, filled in and easy to change. GitHub allows every branch.
7. **What does a fork pull request's Job with an `environment` do?** Example: `preview` deploys every pull request. A
   stranger opens one and a writer approves the Run. The Job gets no secrets, so the deployment cannot work, but it
   could still ask a reviewer and appear in the history as a deployment of `preview`. *Decision:* fail the Job
   with "a pull request from a fork can't deploy". Authors skip it with `if: github.event_name == 'push'`.
8. **Do we add a JSON API now?** The spec of stream 02 expected this stream to add a `deployments` permission, but no
   API route needs one yet. Example: `permissions: { deployments: write }` from a GitHub Workflow would parse and grant
   nothing. *Decision:* no API and no permission in this PR, so `deployments` keeps failing the parse. Streams 05
   (`/api/v1`) and 07 (`cz`) can add a read route with its permission.

## Testing Decisions

- **Parser**: tables for both forms, every refused context and each error with its line, in the package's style; the
  `environment` input type.
- **Gate** (integration): each rule alone and together; a tag named like an allowed branch; a pull request's ref; a rule
  tightened while a Job waits; the timer before and after an approval; an emptied reviewer list; skipped Jobs; two Jobs
  and a matrix on one environment; a re-run; the Run's status and its slot while it waits.
- **Who may decide**: a non-reviewer writer, a reviewer with read access only, a removed collaborator, a team member, the
  starter, the re-runner, the starter behind a token's dispatch, an admin with and without the bypass, a personal access
  token, a Workflow token, the fork **Approve** route on a Run at a gate, a stale attempt.
- **Secrets**: precedence; none for a Job without the key, before approval, after rejection, for a fork Run whatever
  was approved, and for a deleted environment; both server maskers.
- **Races**: two reviewers at once, approve against cancel, delete against claim, two instances on one timer.
- **Runner**: `url` with a Step output, with a secret, with `javascript:`; an older runner never gets a Job with `url`
  and does get one without.
- **UI**: router page checks, and mock and real page in both themes at 1440, 820 and 390, on a scratch database.
- **Real Docker, once, by hand**: build, approval, deploy with an environment secret, a rejection and a timer.

## Out of Scope

- A deployment API, webhooks for deployments, `on: deployment` and custom protection rules.
- Environment variables (`vars`), which Cloudzilla has at no level.
- Organization environments, renaming, and `concurrency` per environment.
- A rollback button: re-running an older Run deploys it again.
- More than one required approval.
- `environment` on a reusable workflow's Job, which stream 03 covers.

## Tickets

| Ticket                                          | Covers                                                        | Blocked by |
| ----------------------------------------------- | ------------------------------------------------------------- | ---------- |
| [01](./issues/01-environments-and-settings.md)  | Tables, service, secrets, reviewers, the settings card        | —          |
| [02](./issues/02-environment-key.md)            | `environment` in the parser and on the Job                    | —          |
| [03](./issues/03-gate-and-waiting.md)           | The gate, the waiting state, timer, expiry, superseding       | 01, 02     |
| [04](./issues/04-approvals.md)                  | Reviews, the Run page, notifications, bypass                  | 03         |
| [05](./issues/05-secrets-and-url.md)            | Secrets at the claim, masking, `url`, protocol 2              | 03         |
| [06](./issues/06-dispatch-input.md)             | The `environment` input type                                  | 01         |
| [07](./issues/07-deploy-history.md)             | Environments and history pages on the Actions tab             | 04, 05     |
| [08](./issues/08-docs-and-end-to-end.md)        | ADR, glossary, full doc pass, real Docker run, roadmap page   | 06, 07     |

## Comments
