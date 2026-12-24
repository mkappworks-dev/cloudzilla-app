# CI triggers: schedule, dispatch inputs and path filters

Created: 2026-12-24
Category: enhancement
Status: done

Stream 1 of v0.11.0 in the [roadmap](../../docs/roadmap/README.md) ([stream 01](../../docs/roadmap/streams/01-ci-triggers.md)). Docs to read first:
[ci](../../docs/ci.md), [ADR 0004](../../docs/adr/0004-workflow-format-is-a-github-actions-subset.md) (the format is a
GitHub Actions subset), [repo-mirrors](../../docs/repo-mirrors.md) (the claim-and-lease scheduler pattern).

## Problem Statement

A Run starts only on a push, a pull request or a bare **Run workflow**. Three things GitHub users rely on fail the parse
today (`docs/ci.md`, Not supported):

- **`schedule`**: no nightly build, no weekly dependency check, no cron-driven job of any kind.
- **`workflow_dispatch` inputs**: a manual Run cannot be told which environment, version or flag to use, so people keep
  one Workflow per variant.
- **`paths` filters**: every Workflow runs on every push, so a docs-only change in a monorepo runs the whole test suite.

A Workflow copied from GitHub that uses any of them fails at once with "unknown key".

## Solution

Accept the three keys with GitHub's meaning, inside the subset ADR 0004 allows:

- `on.schedule` takes a list of `cron:` entries. A background scheduler starts a Run on the default branch's tip when an
  entry comes due.
- `on.workflow_dispatch.inputs` declares typed inputs. **Run workflow** shows a field per input, the API takes an
  `inputs` object, and Steps read them through a new `inputs` context.
- `on.push` and `on.pull_request` take `paths` or `paths-ignore`. A Run starts only when a changed file matches.

Every key used to fail the parse, so no Workflow that parses today changes behaviour.

## User Stories

1. As a maintainer, I want a Workflow to run every night at 02:00 UTC, so that slow suites run without blocking pushes.
2. As a maintainer, I want a scheduled Run to use the default branch's Workflow file, so that a branch cannot schedule
   its own jobs.
3. As a maintainer, I want a Run missed while the server was down to run once when it comes back, not once per missed
   tick.
4. As a self-hoster running two instances, I want each due schedule to start exactly one Run.
5. As a maintainer, I want an archived repository, or one with CI off, to start no scheduled Runs.
6. As a writer, I want **Run workflow** to show the inputs a Workflow declares, with their descriptions and defaults, so
   that I can start a release build for a chosen version.
7. As a writer, I want a required input left empty, a choice outside its options or a number that does not parse to be
   refused with the input's name, so that a bad Run never starts.
8. As a workflow author, I want `${{ inputs.version }}` in a Step and `if: inputs.dry_run`, so that one Workflow covers
   every variant.
9. As a writer, I want a re-run to reuse the original Run's inputs, and the Run page to show them.
10. As an API user, I want `POST …/actions/dispatch` to take `inputs`, so that scripts can start parameterised Runs.
11. As a monorepo maintainer, I want `paths: ['api/**']` on `push` and `pull_request`, so that the API suite runs only
    when API code changes.
12. As a maintainer, I want `paths-ignore: ['docs/**']`, so that a docs-only change starts no build.
13. As a maintainer, I want a new branch's first push compared with the default branch, so that pushing a branch starts
    the Workflows its changes touch.
14. As a reviewer, I want a pull request's filter to see every file the pull request changes, not only the last push's.

## Implementation Decisions

### Parser (`internal/ci/workflow`)

- `Triggers` gains `Schedule []string` (the cron strings), `DispatchInputs []Input` (declaration order) and, on
  `PushTrigger` and `PullRequestTrigger`, `Paths` and `PathsIgnore`.
- **Cron.** Five POSIX fields in UTC: `*`, lists, ranges, steps (`*/15`, `1-30/5`), and month and weekday names
  (`JAN`, `MON`). Day-of-month and day-of-week follow cron's either-matches rule when both are set. No `@daily`
  macros and no seconds field, as on GitHub. `20/15` starts a step at a value, as GitHub documents. A field that starts
  with `*`, `*/2` included, counts as unset for the either-matches rule, as in Vixie cron. An invalid entry, one whose
  day never comes (30 February), a repeated one and more than 20 in one Workflow fail the parse with their line. The matcher lives in the
  `workflow` package and stays pure: `NextAfter(t time.Time) time.Time`.
- **Inputs.** `type` is `string` (default), `boolean`, `choice` or `number`. `environment` is rejected until
  environments ship. Keys: `description`, `required`, `default`, `options` (choice only, non-empty, and the default must
  be one of them). At most 25 inputs, as on GitHub. Input names follow GitHub's rule: letters, digits, `-` and `_`,
  starting with a letter or `_`.
- **Paths.** `paths` and `paths-ignore` take the existing glob syntax, `!` included, plus one GitHub rule branch patterns
  do not follow here: `**/` also matches no directory, so `**/*.md` covers `README.md`. One event may not set both: that
  fails the parse, as on GitHub.
- A pattern that can never match (a leading or trailing `/`, a `.` or `..` segment) or that uses `[`, `]` or `\` fails
  the parse: GitHub's character classes are not supported, and a filter that never matches would pass required checks.
  A filter too expensive to match (pattern bytes times path bytes over 10^9) matches.
- `Triggers.Matches` keeps its signature. `Event` gains `ChangedPaths []string` and `PathsTruncated bool`. A filter with
  no changed paths, or with truncated ones, matches, so an unknown diff never silently skips a Run.

### Path matching (`internal/service`)

- **Push to a branch:** the files changed between the old and new tip, by tree diff, so a force-push works.
- **New branch:** the files changed between the merge base with the default branch and the new tip. With no merge base,
  the filter matches.
- **Tag push:** path filters are ignored for tags, as on GitHub.
- **Pull request:** the files changed between the merge base and the head, the same set as the Files tab.
- Past 3,000 changed files, `PathsTruncated` is set and the filter matches.
- A fork pull request whose files under `.cloudzilla/workflows/` differ from the base branch's current ones ignores the
  filter. Otherwise a fork could turn a required check green, without the approval its Run waits for, through a filter
  it added or one the base branch has since dropped.
- Changed paths are computed once per pushed ref, and only when some Workflow at that commit has a path filter.

### Dispatch inputs (`internal/service`, `internal/handler`, runner)

- `WorkflowRunService.Dispatch` takes `inputs map[string]string`. The service validates them against the Workflow at
  the dispatched commit: unknown name, missing required input, choice outside options, unparseable number. It returns
  a `DispatchInputsError` with one message per input, and the API answers `422` with those messages. Defaults fill the
  inputs left out; one sent empty has no value, so a cleared form field does not fall back to its default.
- A new nullable `workflow_runs.inputs` jsonb column, in migration `184_workflow_run_inputs.sql`, keeps the resolved
  values, typed (`{"dry_run": true, "count": 3}`), so nothing re-reads the Workflow to know a type. A re-run reuses them.
- A new `inputs` expression context reaches the server (`if:`, `concurrency`) and the runner (`runnerapi` job spec).
  A `boolean` input is a real boolean, so `if: inputs.dry_run` is false when unchecked, and a `number` input is a
  number. `github.event.inputs` stays unsupported and fails the parse.
- An input interpolated into `run:` is a script-injection risk, as on GitHub. `docs/ci.md` points at the existing
  "pass it through `env:`" pattern.
- **UI.** The **Run workflow** popover renders the selected Workflow's inputs: a text box, a checkbox, a select or a
  number box. It re-fetches the input fields as an HTMX fragment when the Workflow or ref changes. A validation error
  re-renders the popover with the message under each field. The Run page lists the inputs of a dispatched Run. The
  standing mock (`mockups/`) changes in the same PR.

### Schedule (`internal/service`, `internal/store`, migration)

- A new `workflow_schedules` table, in migration `185_create_workflow_schedules.sql`: `repo_id`, `workflow_path`, `cron`,
  `next_run_at`, `claimed_until`, unique on (`repo_id`, `workflow_path`, `cron`). It is a cache of the default branch's
  Workflows, never edited by hand.
- **Sync.** After a push that moves the default branch, and after the default branch changes, the service re-reads that
  branch's Workflow files and replaces the repository's rows in one transaction. A file that does not parse contributes
  no rows, so a broken Workflow on the default branch cannot spam failed Runs. A pull mirror's sync does not go through
  `OnPush` (confirmed), so `MirrorService.Sync` calls the same sync when it moves or changes the default branch.
- **Mirrors start no scheduled Runs** (maintainer's decision): the upstream's owner could otherwise run code on this
  instance with the repository's secrets. The rows stay, so schedules start when mirroring stops.
- **Scheduler.** `WorkflowRunService` gains a scheduler loop on the mirror pattern: every 30 seconds it claims due rows
  with `FOR UPDATE SKIP LOCKED` and a two-minute lease, creates the Run, then sets `next_run_at = NextAfter(now)` and
  drops the lease. Several instances therefore start each due schedule once, a tick missed during downtime runs once, and
  one whose instance dies before the Run exists is claimed again when the lease ends. A start that fails is retried the
  same way until the tick is an hour old.
- Migration 185 also adds `schedule` to the `workflow_runs.event` check.
- A scheduled Run has event `schedule`, the default branch's ref and tip, no trigger user (`github.actor` falls back to
  the owner, as today), and posts commit statuses like any other Run. A scheduled Run replaces an older queued scheduled
  Run of the same Workflow. Scheduled and other Runs never replace each other (maintainer's decision), or a push-only
  Job could be dropped. If the previous scheduled Run of a Workflow started less than 5 minutes ago, the scheduler skips
  the tick, as GitHub does. The check allows 30 seconds of poll lateness, or `*/5` would lose ticks.
- `eligible` already skips archived, deleted and CI-off repositories. Rows stay, so turning CI back on resumes the
  schedule.
- The Actions tab's trigger filter gains **Schedule**.

### Docs

`docs/ci.md`: move the three keys from Not supported to Supported keys; add Schedule, Inputs and Path filters
sections, including the "Skipped: no matching paths" status for required checks. `docs/api-reference.md`: the `inputs`
body field and the `422` shape.

### Decisions (maintainer, 2026-12-24)

- **A filtered-out Workflow passes its required checks.** When `paths` or `paths-ignore` skips a Workflow on a push or
  pull request, each of its Jobs' `ci/<job id>` contexts gets `success` with "Skipped: no matching paths", linked to no
  Run. If the commit already has a status on that context (another Run's, or one external CI posted), nothing is posted,
  so a real result is never overwritten. GitHub posts nothing and leaves the required check pending forever; this is a deliberate departure.
- **Schedules never switch themselves off.** They run until the Workflow file changes, CI is turned off or the
  repository is archived. No `ci.schedule_idle_days`.
- **Fixed 5-minute floor.** The scheduler skips a tick when the previous scheduled Run of that Workflow started less
  than 5 minutes ago. It is a constant, not a setting.

## Testing Decisions

- Parser: table tests for every cron form and error, input declarations and errors, `paths`/`paths-ignore` errors, and
  `NextAfter` across month ends, leap days and the day-of-month/day-of-week rule.
- Path matching: unit tests on `Triggers.Matches` with changed paths. Integration tests on a real repository: a
  docs-only push skips, an API push runs, a new branch compares with the default branch, a tag ignores the filter, and a
  pull request sees all its files.
- Dispatch: service tests for each validation error and for defaults; an API test for the `422` body; a re-run keeps the
  inputs; the runner receives `inputs` and a boolean input evaluates as a boolean.
- Schedule: store tests that two concurrent claims start one Run; a service test with a fake clock that a missed hour
  starts one Run; sync tests for a push to the default branch, a broken file, and a default-branch change.
- UI: a router page check that the popover renders each input type, and the visual check in both themes at 1440, 820
  and 390.

## Out of Scope

- `schedule` on a branch other than the default branch (GitHub does not support it either).
- `workflow_dispatch` input type `environment` (waits on `feat/ci-environments`).
- `github.event.*` beyond what exists today.
- `paths` on `schedule` and `workflow_dispatch` (meaningless there; rejected, as on GitHub).
- A `cz` command for dispatch.

## Tickets

| Ticket                                    | Covers                                                        | Blocked by |
| ----------------------------------------- | ------------------------------------------------------------- | ---------- |
| [01](./issues/01-paths-filters.md)        | `paths`/`paths-ignore`, changed paths, skipped-check statuses | —          |
| [02](./issues/02-dispatch-inputs-core.md) | Input declarations, validation, storage, `inputs` context     | —          |
| [03](./issues/03-dispatch-inputs-ui.md)   | Run workflow form, Run page inputs, mock                      | 02         |
| [04](./issues/04-cron-parser.md)          | `on.schedule` parsing and `NextAfter`                         | —          |
| [05](./issues/05-schedule-runs.md)        | `workflow_schedules`, sync, scheduler, Schedule filter        | 04         |

01, 02 and 04 all touch `Triggers` in `internal/ci/workflow/workflow.go`: commit them one at a time on the branch.

## Comments
