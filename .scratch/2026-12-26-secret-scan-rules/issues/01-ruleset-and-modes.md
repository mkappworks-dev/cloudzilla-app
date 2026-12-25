# 01: A ruleset with modes, paths and issuer tokens

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: None

Spec: [../spec.md](../spec.md) (Modes, Paths, Scanner; decision 1)

## What to build

- An immutable `Ruleset` in `internal/secretscan` holding built-in rules, custom rules, modes and globs. `Scan` and `ScanUnfiltered` become its methods.
- `Finding` carries the resolved mode; `Confidence` goes. The default ruleset behaves as today.
- Move `globRegexp` from `internal/ci/workflow/trigger.go` to a shared package.
- Built-in rules for GitHub, GitLab, Slack, Stripe and Google tokens. Check each format against the issuer's documentation.

## Files

- `internal/secretscan/`, `internal/ci/workflow/trigger.go`
- `internal/service/push_scan_service.go`, `push_scan_web.go`, `secret_scan_service.go`, `code_service_secret.go`
- `docs/secret-scanning.md`

## Acceptance criteria

- [ ] A path lowers a mode and never raises one; an enforced rule and `cloudzilla_token` ignore paths
- [ ] Each new rule has a hit and a near miss
- [ ] The package imports no store and no service
- [ ] The existing push, web editor and history scan tests pass unchanged except for the renamed field
