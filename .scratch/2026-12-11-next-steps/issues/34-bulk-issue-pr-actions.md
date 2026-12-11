# 34: Bulk close, label, assign and milestone on issue and PR lists

Created: 2026-12-11
Category: enhancement
Status: needs-triage

Spec: [spec.md](../spec.md) (Stream 5: scale and forge depth)

Type: gap · Effort: M-L · Evidence: verified in code

## Evidence

- No checkboxes in `pages/issues.templ`, `pages/pulls.templ`, `pages/account_issues.templ`; no bulk route for issues or PRs in `router.go`
- Notifications already have the selection-bar pattern and bulk endpoints (`notification_handler.go:46-87`)

## User impact

Triage means opening every issue one by one.

## What to build

- [ ] Selection bar reusing the notifications pattern
- [ ] Bulk service method with a permission check per item
- [ ] Mocks updated
