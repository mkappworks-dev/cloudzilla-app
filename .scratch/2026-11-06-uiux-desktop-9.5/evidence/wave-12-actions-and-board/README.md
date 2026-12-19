# Wave 12: actions and board (tickets 168, 169, 170)

One sheet per state and width (1440, 820, 390): columns are the page before the branch, the page after it and the
standing mock; rows are light and dark. Full-page shots are cut at a fixed height; `project-card-move-menu` is the
viewport with the first card's Move menu open.

| State                    | Seed address                                       |
| ------------------------ | -------------------------------------------------- |
| `actions-empty`          | `beatriz-fischer/brave-relay/actions` (no workflow) |
| `actions-no-runs`        | `siteadmin/bright-cache/actions` (workflow, no Run) |
| `actions-statuses-empty` | `siteadmin/bright-cache/actions?source=statuses`   |
| `actions-run`            | `siteadmin/frosty-router/actions/runs/4`           |
| `project-board`          | `beatriz-fischer/brave-relay/projects/1`           |
| `project-card-move-menu` | the same board, Move menu open                     |

Throwaway server on a scratch `postgres:18-alpine`, `cz-admin seed --users 12 --orgs 2 --repos 10`, signed in as the
seed superadmin with a writer row on `brave-relay` so the board shows its card menus. Mocks served by
`node mockups/server.js`. Captured with the cached `playwright-core` and `chromium_headless_shell-1248`.
