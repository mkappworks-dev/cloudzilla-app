# Audit log: filters and rows in one time zone

Created: 2026-12-14
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-7` | `.worktrees/fix+uiux-polish-wave-7` | — | polish (wave 6 findings) | XS | Content +0.1 |

## Problem

The audit log's date filters are labelled "From (UTC)" and "To (UTC)" (`audit_log.templ:56`, `:60`), but every
row time renders in the viewer's zone ("Dec 14, 2026 03:13 GMT+1", `timefmt.DateTime`). An admin can't tell which day
a filter boundary falls on (`admin-audit-log`, `admin-audit-log-filtered`; Claude).

Shot names refer to the wave 6 capture (spec.md, Comments, 2026-12-14).

## Scope

- Filters and rows use one zone: either rows in UTC on this page, or filters in the viewer's zone with the
  conversion done server-side. The label names the zone either way.
- `docs/` mentions of the filter zone updated.

## Acceptance criteria

- [x] Each item in Scope done
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 6 re-score): opened by ticket 22.

2026-12-14 (triage): ready-for-agent. Decisions:

- The server is already consistent: `timefmt.DateTime` renders UTC with a "UTC" suffix and the filters parse UTC days
  (`audit_page_handler.go:33`). What differs is `static/local-time.js`, which rewrites every `<time datetime>` into the
  viewer's zone ("GMT+1"). Choose rows in UTC on this page: set `data-local-time="fixed"` on the two `<time>` elements in
  `audit_log.templ` (`:91`, `:121`). `localize` skips elements that already carry a mode, so no JS change. The tooltip on
  the row stays the UTC instant. Filters keep "(UTC)".
- Docs: `docs/access-control.md:975-977` already says UTC; add that the page keeps the times in UTC whatever the
  browser's zone. Note the `fixed` opt-out where `local-time.js` is documented, if anywhere.
- Test: a render test that the audit page's `<time>` carries `data-local-time="fixed"`.
- Mock: `mockups/audit_log.html`; check `local-time.js` is not rewriting it either.

2026-12-14 (triage): all of 71–78 ship as one branch and one PR, `fix/uiux-polish-wave-7`, a commit per ticket in number order. `Blocked by` is that commit order.

2026-12-14 (implemented): the server already rendered UTC (`timefmt.DateTime`, UTC filter days); `static/local-time.js` was rewriting the row times into the viewer's zone. The audit log's `<time>` elements now carry `data-local-time="fixed"`, which the script skips, so filters, labels and rows are all UTC. `docs/access-control.md` says so; `audit_log_test.go` asserts every `<time>` opts out. Checked on the real page with the browser in Europe/Berlin (rows read "03:10 UTC") and the mock at 1440 in light and dark.
