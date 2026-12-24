# 04: cz-runner: service containers

Created: 2026-12-24
Category: enhancement
Status: done
Blocked by: —

Spec: [../spec.md](../spec.md) (`services`)

## What to build

- `internal/ci/runner/services.go`: create, start, wait for health, collect logs, remove. `ServiceSpec` goes in a new
  file, `internal/ci/runnerapi/services.go`. Ticket 08 calls it from the Job.
- Hardening shared with the Job container; `--service-user=image`, `--service-cpus` and `--service-memory` on
  `cz-runner run`.
- `env` through a `0600` env file; a newline in a value is an error.
- Private pulls through a throwaway Docker config directory, keeping the operator's Docker endpoint. Record the image
  beside the config before the pull; remove it after the Job unless the host already had it.
- Cleanup removes containers by label with their anonymous volumes. `Sweep` does the same, spares the held Job's
  services (`cz-job-1-…` but not `cz-job-12`), and removes recorded private images.

## Files

- `internal/ci/runner/services.go` (new), `docker.go`, `sweep.go`, `internal/ci/runnerapi/services.go` (new)
- `cmd/cz-runner/main.go`

## Acceptance criteria

- [x] Stub-docker tests assert the exact flags in both user modes, and that no field loosens them
- [x] No secret or credential appears in any argument; nothing is written to the operator's Docker config
- [x] An unhealthy or exited service returns its name and last 50 lines; the wait stops when the Job is cancelled
- [x] Cleanup after failure, cancel and timeout; the sweep spares the held Job and clears a dead one, images included
- [x] An image outside `allowed_images` is refused

## Notes

- Ticket 08 calls `startServices` and `awaitServices` from the Job, writes `ServiceError.Logs` to the masked log, and
  documents the three flags in `docs/ci.md`. `removeJob` already runs at the end of every Job.
- Checked with Docker 29: postgres and redis start in both user modes, a private pull from a password-protected registry
  works and its image goes with the Job, and a sweep clears the leftovers.
