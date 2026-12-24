# 07: `permissions`, minting the Workflow token and the runner protocol number

Created: 2026-12-24
Category: enhancement
Status: ready-for-agent
Blocked by: 01, stream 01 merged

Spec: [../spec.md](../spec.md) (`permissions`, Runner protocol)

## What to build

- Parse `permissions` on the Workflow and the Job, with all forms and errors.
- One function computes the effective set from the request and its ceilings; fork Runs cap at `read`. Stored on the Job
  at Run creation and again on a re-run.
- Mint at claim, send in `JobSpec`, expose as `github.token` and as `secrets.GITHUB_TOKEN` when no stored secret has the
  name; add `github.server_url` and `GITHUB_SERVER_URL`. Mask on the runner, and by shape on the server.
- Pushes and pull requests by the bot start no Runs; dispatch does.
- The protocol number: in `ClaimRequest`, on the Job (new migration), in the claim query, and on the Run page's
  no-runner notice, with its mock.
- The Job's log opens with the token's permissions.
- `docs/ci.md`: the token, `permissions`, and the packages recipe rewritten to use it.

## Files

- `internal/ci/workflow/`, `internal/ci/runnerapi/runnerapi.go`, `internal/ci/runner/job.go`, `loop.go`
- `internal/service/workflow_run_create.go`, `ci_runner_service.go`, `internal/store/workflow_run_store.go`
- `internal/view/pages/actions_run.templ`, `mockups/actions_run.html`, `docs/ci.md`, `docs/package-registry.md`

## Acceptance criteria

- [ ] Parser tests for each form, a Job replacing the Workflow, and an unsupported name
- [ ] No key gives `contents: read` and `packages: read`; a fork Run with `write-all` gets only reads
- [ ] The token works from claim to finish and is `401` after cancel, finish and runner lost
- [ ] It is masked in the log by the runner, and by the server when the runner does not
- [ ] A push and a pull request by the bot start no Run; a dispatch does
- [ ] A Job with new keys is not claimed by an old runner, and the Run page says why
- [ ] Docs and mock updated; the notice checked in light and dark at 1440, 820 and 390
