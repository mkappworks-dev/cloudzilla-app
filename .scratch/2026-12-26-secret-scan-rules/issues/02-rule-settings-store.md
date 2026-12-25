# 02: Rule settings: tables, resolution and the four callers

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 01

Spec: [../spec.md](../spec.md) (Modes, Data, Scanner, Access and audit; decision 2)

## What to build

- Migration (next free number) for `secret_scan_rules`, `secret_scan_rule_modes` and `secret_scan_paths`, with the default paths.
- `SecretRuleService`: `For(repoID)`, resolution order, enforced floors, cache dropped on write, writes checked with `CanManage` or superadmin, audit events.
- The push scan loads its ruleset in `Begin`. The web editor check, history scan and snippet reader use the service too.

## Files

- `internal/db/migrations/`, `internal/model/`, `internal/store/`, `internal/store/stores.go`
- `internal/service/secret_rule_service.go`, `internal/service/services.go`, `internal/model/audit_log.go`

## Acceptance criteria

- [ ] Repository mode, instance mode, built-in default resolve in that order, and an enforced instance mode raises a weaker repository mode
- [ ] A repository cannot store a mode below an enforced one
- [ ] Over HTTP and SSH: `alert` lets a push through and files an alert; a test path does not block; an enforced rule blocks on a test path; `off` files nothing
- [ ] A failed ruleset load is logged and still blocks a private key
- [ ] `secret_scanning.push_protection: false` blocks nothing
