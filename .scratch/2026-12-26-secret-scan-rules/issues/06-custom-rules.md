# 06: Custom rules and the dry run

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 04, 05

Spec: [../spec.md](../spec.md) (Custom rules, Pages)

## What to build

- Add, edit and delete for a repository and for the instance.
- The dry run: matches as path, line and masked hint, within the push budget, writing nothing.
- `secret_type` `custom:<id>`, with the rule's name on pages, in notifications and in the pusher's line.

## Files

- `internal/service/secret_rule_service.go`, `internal/service/push_scan_service.go`
- `internal/handler/`, `internal/view/pages/`
- `mockups/settings.html`, `mockups/admin_secret_scanning.html`

## Acceptance criteria

- [ ] `block` without a dry run of the current expression is a `422`; editing the expression sets the mode to `alert`
- [ ] An expression that does not compile, matches an empty string or is over 500 characters is refused with its reason
- [ ] A dry run shows no unmasked value, logs none, and says when it stopped at its budget
- [ ] A deleted rule's alerts keep their name and masked snippet
- [ ] A refused push names the rule, over HTTP and SSH
- [ ] Page and mock checked in light and dark at 1440, 820 and 390
