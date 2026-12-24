# 06: `defaults` and expressions in working-directory

Created: 2026-12-24
Category: enhancement
Status: ready-for-agent
Blocked by: stream 01 merged

Spec: [../spec.md](../spec.md) (`defaults`)

## What to build

- Parse `defaults.run.shell` and `defaults.run.working-directory` on the Workflow and the Job, and write the merged
  result into each Step.
- The runner resolves expressions in `working-directory` before it checks that the path stays in the workspace.
- `docs/ci.md`: supported keys.

## Files

- `internal/ci/workflow/workflow.go`, `internal/ci/runner/job.go`, `docs/ci.md`

## Acceptance criteria

- [ ] Step beats Job beats Workflow, key by key
- [ ] An unknown key under `defaults` or `run`, and an unknown shell, fail with the line
- [ ] `working-directory: ${{ matrix.dir }}` works, and a value that resolves outside the workspace fails the Step
- [ ] Docs updated
