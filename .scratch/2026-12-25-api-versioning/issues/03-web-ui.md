# 03: Point the web UI at /api/v1

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 01

Spec: [../spec.md](../spec.md) (The web UI; decision 2)

## What to build

- URLs that people copy from a page show `/api/v1`.
- The templates, the Go code that builds their URLs, `kanban.js` and `saved-replies.js`, and a
  test that fails on an unversioned `/api/` path in them.

## Files

- `internal/view/`, `internal/handler/`, `cmd/server/frontend/static/`, `mockups/`, `tests/a11y/`

## Acceptance criteria

- [ ] The commit status and generic package examples show `/api/v1`, and so do their mocks
- [ ] No page calls an unversioned path
