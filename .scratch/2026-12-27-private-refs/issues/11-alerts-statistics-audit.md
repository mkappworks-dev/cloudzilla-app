# 11: Secret alerts, statistics, audit, export

Created: 2026-12-27
Category: enhancement
Status: ready-for-agent
Blocked by: 04, 05

Spec: [../spec.md](../spec.md) (Secret scanning; Audit; Every read path)

## What to build

- `list_id` on alert locations and events, cleared on publishing.
- Commit statistics from the public view, live and on rebuild.
- No branch names in private audit entries, the existing rule bypass entries included.
- Account export with the viewer's rule.

## Files

- `internal/service/secret_alert_service.go`, `secret_scan_service.go`, `push_scan_*.go`, `repo_service_push.go`,
  `code_service_backfill.go`, `branch_protection_rules.go`, `push_rule_merge.go`
- `internal/store/secret_alert_store.go`, `commit_stats_store.go`, `export_data_store.go`

## Acceptance criteria

- [ ] An uninvited writer sees no alert, count, snippet or number of a private branch, and sees it once published
- [ ] A private commit is counted once, when it is published
- [ ] The audit API and page hold no private branch name for any action
