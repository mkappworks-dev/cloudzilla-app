# 08: Settings, cleanup and backup

Created: 2026-12-28
Category: enhancement
Status: ready-for-agent
Blocked by: 03

Spec: [../spec.md](../spec.md) (Settings; The index)

## What to build

- The `code_navigation` settings, daily cleanup, and leaving the rows out of `cz-admin backup`.

## Acceptance criteria

- [ ] Off means no trace on the pages and 404 on the routes
- [ ] Cleanup never removes data that a running lookup needs
- [ ] A restored instance works and builds again
