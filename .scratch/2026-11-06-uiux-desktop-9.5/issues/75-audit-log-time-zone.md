# Audit log: filters and rows in one time zone

Created: 2026-12-14
Category: bug
Status: needs-triage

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

- [ ] Each item in Scope done
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 6 re-score): opened by ticket 22.
