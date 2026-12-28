# 08: Settings, cleanup and backup

Created: 2026-12-28
Category: enhancement
Status: done
Blocked by: 03

Spec: [../spec.md](../spec.md) (Settings; The index)

## What to build

- The `code_navigation` settings, daily cleanup, and leaving the rows out of `cz-admin backup`.

## Acceptance criteria

- [x] Off means no trace on the pages and 404 on the routes
- [x] Cleanup never removes data that a running lookup needs
- [x] A restored instance works and builds again
