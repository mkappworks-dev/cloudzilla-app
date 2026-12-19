# Wave 13: board filter, log toolbar, project rows and command palette (tickets 178, 183, 184, 188)

One sheet per state and width (1440, 820, 390): columns are the page before the branch, the page after it and the
standing mock; rows are light and dark. `projects-row-menu` has no before column: the menu is new. Full-page shots are
cut at a fixed height; the other states are the viewport.

| State                        | Seed address                                                         | Ticket |
| ---------------------------- | -------------------------------------------------------------------- | ------ |
| `board-filter-unknown-label` | `siteadmin/rapid-kiln/projects/1#q=label:bug label:bgu`, Label open  | 178    |
| `log-search`                 | `northwind-dev/rusty-harbor/actions/runs/2`, search `FAIL`, Next     | 183    |
| `log-jump-to-failure`        | the same run, Jump to failure                                        | 183    |
| `projects`                   | `siteadmin/rapid-kiln/projects`                                      | 184    |
| `projects-row-menu`          | the same list, the first row's actions menu open                     | 184    |
| `command-palette`            | `siteadmin/rapid-kiln`, Ctrl+K, after visiting two other repositories | 188    |

The mock states are `project_board.html#q=label:bug+label:bgu`, `actions_run.html` (search `FAIL`, Next; Jump to
failure), `project.html` and the palette on `issues.html`.

Throwaway server on a scratch `postgres:18-alpine`, `cz-admin seed --users 12 --orgs 2 --repos 10`, signed in as the
seed superadmin. The before build is a `git archive` of `origin/main` at `31c6efbd`; both builds shared the database.
Mocks served by `node mockups/server.js`. Captured with the cached `playwright-core` and `chromium_headless_shell-1248`;
no state scrolls sideways at any width.
