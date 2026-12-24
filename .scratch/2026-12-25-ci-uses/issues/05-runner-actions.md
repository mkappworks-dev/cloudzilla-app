# 05: Run actions in `cz-runner`

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 02

Spec: [../spec.md](../spec.md) (Composite actions, `GITHUB_PATH`, Files on the runner, Runner protocol)

## What to build

- Job-spec fields for frames and sources, and the next protocol number.
- The call that serves an action's files, bound to the per-job token, its Job and an index of that Job.
- Streaming the files into the container before the first Step.
- Frames: `if`, `with`, `env`, timeout and outputs, each worked out when it is reached, once.
- `GITHUB_ACTION_PATH`, `github.action_path` and `GITHUB_PATH`.

## Files

- `internal/ci/runnerapi/`, `internal/ci/runner/job.go`, `outputs.go`, new `actions.go`
- `internal/handler/`: a new `ci_runner_action_handler.go`; `internal/router/router.go`
- `internal/service/workflow_token_service.go` (`runnerProtocol`)

## Acceptance criteria

- [ ] Stub-docker tests: nested frames, a skipped call, a call's timeout, a failed inner Step
- [ ] An input whose value holds `${{ secrets.X }}` as text is passed on as text
- [ ] An inner Step's outputs are not visible to the caller, only the action's `outputs` are
- [ ] `GITHUB_PATH` works between ordinary Steps, and refuses a relative path, `:` and NUL
- [ ] Another Job's token, an index out of range and an ended Job are refused
- [ ] No secret appears in a docker argument, and nothing is left on the host
- [ ] A runner with the older protocol never claims such a Job, and its page says why
