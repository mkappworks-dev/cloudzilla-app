# Path filters on push and pull_request

Created: 2026-12-24
Category: enhancement
Status: done

Spec: [CI triggers](../spec.md).

## Scope

- Parse `paths` and `paths-ignore` under `on.push` and `on.pull_request`; both on one event fails the parse with its line.
- `workflow.Event` gains `ChangedPaths` and `PathsTruncated`; `Triggers.Matches` applies the filters, matching when the
  paths are empty or truncated.
- Changed paths in the service: push (old to new tip by tree diff), new branch (merge base with the default branch to
  the tip; no merge base matches), pull request (merge base to head). Tags ignore the filters. Past 3,000 files, truncated.
  Computed once per pushed ref and only when a Workflow at that commit has a filter.
- A Workflow skipped by its filter posts `success` "Skipped: no matching paths" on each Job's `ci/<job id>` context,
  unless another Run on the commit owns that context.
- `docs/ci.md`: Path filters section; move `paths` out of Not supported.

## Files

- `internal/ci/workflow/workflow.go`, `trigger.go`, tests
- `internal/service/workflow_run_create.go`, a changed-paths helper in `internal/service/code_service_*.go`

## Acceptance criteria

- [x] Parser table tests for both keys, `!` patterns and the both-keys error
- [x] Integration tests: docs-only push skips, API push runs, new branch compares with the default branch, tag ignores
      the filter, pull request sees every file it changes, more than 3,000 files runs
- [x] A skipped Workflow's required check passes; a context owned by another Run on the commit is left alone
- [x] `docs/ci.md` updated
