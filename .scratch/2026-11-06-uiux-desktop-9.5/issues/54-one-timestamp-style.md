# One timestamp style and time zone

Created: 2026-12-12
Category: enhancement
Status: ready-for-agent
Blocked by: 53

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-5` | `.worktrees/fix+uiux-polish-wave-5` | — | polish (wave 4 findings) | M | Content +0.2, Visual +0.1 |

## Problem

Times mix zones and styles (wave 4, Claude): the commit list says 17:48 UTC, the commit page and audit log say
GMT+1, the admin banner says UTC, token expiry is raw ISO with a Z, and the repository file table mixes "19 minutes
ago" with "Nov 12, 2026" (`repo-commit`, `repo-commits`, `admin-audit-log`, `repo-home`).

Shot names refer to the wave 4 capture (spec.md, Comments, 2026-12-12).

## Scope

- Every server-rendered time goes through one `timefmt` helper and one `<time>` markup that `local-time.js` upgrades
  to the viewer's zone, with the absolute time in a tooltip.
- Relative times up to a week, then a date, everywhere a list shows "updated".
- No raw ISO strings on any page.

## Files

- `internal/timefmt/`, `static/local-time.js`, templates that format times directly (grep `.Format(` in `internal/view`)

## Acceptance criteria

- [x] Each item in Scope done
- [x] `local-time.js` also upgrades `timefmt.Clock` text and the admin mode banner; every upgraded time has the UTC instant in its tooltip
- [x] A Go test fails on `.Format(` in `internal/view/**/*.templ` outside an allowlist (heatmap, date picker), so stragglers can't return
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-12 (wave 4 re-score): opened by ticket 22.

2026-12-13 (triage): ready-for-agent. Decisions:

- The helper already exists: `internal/view/timefmt` (`Relative`, `Date`, `DateTime`, `Clock`, `MonthYear`) and
  `local-time.js`, which upgrades any `<time datetime>` whose text matches the `DateTime` pattern. The audit log already
  goes through it. The mixed zones come from `Clock` ("17:48 UTC", commit list and admin banner), which the script's
  pattern skips, and from about 96 direct `.Format(` calls (invitations, IP allowlist, signing key, token expiry, the
  settings export line).
- Time of day follows the viewer's zone everywhere, the audit log included, with the UTC instant in the tooltip so a row
  still reconciles with server logs. Calendar days (`Date`, due dates) stay UTC so they don't move with the viewer.
  Without JavaScript the text stays UTC and says so.
- Guard the sweep with a test that scans the `.templ` sources for `.Format(`, allowlist in the test.
- Corrected path: `internal/view/timefmt/`, not `internal/timefmt/`; `local-time.js` is in
  `cmd/server/frontend/static/`.

Order: after 53 (both edit the pull request templates). 55 and 57 wait for this ticket.

2026-12-13 (triage): all of 53–61 ship as one branch and one PR, `fix/uiux-polish-wave-5`, a commit per ticket in the order 53, 54, 55, 56, 57, 58, 59, 60, 61. `Blocked by` is that commit order. 60 stays its own commit so the vendored bundle can be reverted alone.
