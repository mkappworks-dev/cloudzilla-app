# 04: One pager

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent

Spec: [spec.md](../spec.md) (One pager)

**What to build:** `components.Pager`, `← Previous · Page N of M · Next →`, replacing every pager.

**Blocked by:** 01, 02 (they edit the same pages).

- [x] `components/pagination.templ`: `Pager(page, totalPages int, prevURL, nextURL string)`, `totalPages` 0 =
      unknown; missing directions as `<span aria-disabled="true">`; nothing on a lone page. `Pagination`,
      `PaginationLabeled` and `PaginationWithCount` go
- [x] Callers moved: `Pagination` (activity, gists); `PaginationLabeled` (commits, every `actions.templ` call site,
      security_secrets); `PaginationWithCount` (admin_users, audit_log, explore, pulls, issues, account_issues,
      account_pulls, code_search)
- [x] Hand-written pagers moved: account_repos, `user.templ` `profilePagination` (repositories, stars and gists
      tabs), milestone_detail (range text goes), notifications, topic
- [x] Known-total lists pass their total; unknown-total lists pass 0; no new count queries
- [x] `grep -rnE "Pagination|Newer|Older|‹ Previous" internal/view --include='*.templ'` finds no pager left
- [x] Component tests: known total, unknown total, first, last and single page
- [x] `activity_pagination_test.go` and `activity_page_handler_test.go` updated: first and last pages now carry a
      disabled control, not an absent one
- [ ] Mocks: activity, gists, commits, actions, security_secrets, admin_users, audit_log, explore, pulls, issues,
      my_issues, my_pulls, code_search, my_repositories, profile, milestone_detail, notifications, topic. Checked at
      1440×900 in light and dark, mock and real page, screenshots of both in the PR
