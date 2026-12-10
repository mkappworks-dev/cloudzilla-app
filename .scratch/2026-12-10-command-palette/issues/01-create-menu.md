# 01: Create menu in the top bar

Created: 2026-12-10
Category: enhancement
Status: done

Spec: [spec.md](../spec.md) (Create menu)

**What to build:** the `+ ▾` dropdown left of the notifications bell, listing what the viewer can create from the current page.

**Blocked by:** None (can start immediately).

- [x] A function in `internal/view` over `BasePage` returns groups of {label, href, icon}
- [x] Repository group gated as in the spec's table; each gate checked against the target handler, with mirror and archived flags added to `RepoSubnavInfo` in `withRepoSubnav` where needed
- [x] "New repository in {org}" only where `PageNewRepo` would honour `?owner={org}`
- [x] Hidden for anonymous visitors, while setup is pending, and below `sm`
- [x] Unit tests: reader, writer, mirror, archived, features off, org page with and without create rights
- [x] Layout render test: absent for anonymous visitors
- [x] `mockups/shell.js` already renders the menu; keep it in step with what ships
