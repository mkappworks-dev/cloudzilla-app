# 03: Re-check open alerts after a rule change

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 02

Spec: [../spec.md](../spec.md) (Re-check, Data)

## What to build

- A re-check flag on `repo_secret_scans`, run by the history scan's worker under its lease.
- Close an alert none of whose locations is still a finding, with the resolution `rule_changed` and an event.
- `IsClosed` leaves `rule_changed` out, and `Record` reopens such an alert on a new finding.
- A stricter or new rule also queues a history scan. The migration queues one re-check for every repository.

## Files

- `internal/service/secret_scan_service.go`, `secret_backfill_scheduler.go`, `secret_alert_service.go`
- `internal/store/secret_scan_store.go`, `secret_alert_store.go`, `internal/model/secret_scan.go`
- `internal/view/pages/security_secrets.templ`, `security_secret_alert.templ`

## Acceptance criteria

- [ ] An obsolete alert closes; one whose commit is gone stays open
- [ ] A `rule_changed` alert reopens, notifies and blocks once a rule matches it again
- [ ] An alert closed as `false_positive` stays closed through a re-check and a rule change
- [ ] A settings change made during a re-check is not lost
- [ ] The list and the alert page match their mocks, without a Reopen button for `rule_changed`
