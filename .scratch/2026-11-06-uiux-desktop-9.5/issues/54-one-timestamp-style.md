# One timestamp style and time zone

Created: 2026-12-12
Category: enhancement
Status: needs-triage
Blocked by: —

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/one-timestamp-style` | `.worktrees/fix+one-timestamp-style` | — | polish (wave 4 findings) | M | Content +0.2, Visual +0.1 |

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

- [ ] Each item in Scope done
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-12 (wave 4 re-score): opened by ticket 22.
