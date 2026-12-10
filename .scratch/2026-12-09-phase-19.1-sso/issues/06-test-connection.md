# Test connection

Created: 2026-12-09
Category: enhancement
Status: done
Blocked by: 02, 05

PR 3. See [spec.md](../spec.md).

## Acceptance criteria

- [x] `POST /admin/sso/test` saves nothing and takes the confirmation.
- [x] A stored password is never sent to a changed host, port or TLS setting.
- [x] The metadata fetch can't reach private addresses beyond what repository import allows.
- [x] Settings page, mocks, docs and ROADMAP updated.
