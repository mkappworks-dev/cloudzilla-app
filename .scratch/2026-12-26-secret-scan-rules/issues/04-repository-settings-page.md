# 04: Repository settings section: modes and paths

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 02, 03

Spec: [../spec.md](../spec.md) (Pages, Access and audit)

## What to build

- A Secret scanning section on the repository settings page, with the rules and paths cards.
- `/{owner}/{repo}/security/rules`, read-only for a writer, and the Scanning rules button on the Security tab.
- The re-check banners and the push protection warning.

## Files

- `internal/handler/secret_rules_page_handler.go`, `secret_rules_handler.go`, `internal/router/router.go`
- `internal/view/viewmodels_security.go`, `internal/view/pages/`
- `mockups/settings.html`, `mockups/security_rules.html`, `mockups/security_secrets.html`

## Acceptance criteria

- [ ] A writer gets the read-only page and a `403` on every write; a reader and an anonymous visitor get the missing-repository `404`
- [ ] API and Workflow tokens reach none of the routes
- [ ] An enforced rule offers only the modes at or above its floor
- [ ] A glob that does not compile is refused and the form keeps what was typed
- [ ] Page and mock checked in light and dark at 1440, 820 and 390
