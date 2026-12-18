# Wide tables on phones

Created: 2026-12-18
Category: bug
Status: done

From the wave 11 re-score (audit.md, "Wave 11 re-score"): Codex finding 4 and two Claude shards (`admin-users`,
`w11-admin-users-two-factor`, `audit-log`, `home` at 390).

## Problem

At 390 the admin Users table shows User and Email, the audit log Time and Actor, and the dashboard repository table
Name and Language. Users and the dashboard scroll sideways with no visible cue; the audit log's wrapper was
`overflow-hidden`, so Action, Target and the rest could not be reached at all.

## Scope

- The audit log table wrapper scrolls (`overflow-x-auto`).
- The three table wrappers carry `data-scroll-strip`, so `scroll-strip.js` (ticket 139) marks and fades the edge that
  has more.
- Mocks: `audit_log.html`, `admin_users.html`, `home.html`.

## Acceptance criteria

- [x] At 390 the audit log scrolls to its last column, and each of the three tables fades its right edge until it is
      scrolled there, in both themes
- [x] At 1440 the tables are unchanged
- [x] Mock and real match

## Comments

2026-12-18 (triage): ready-for-agent.

**Claude, 2026-12-18.** Checked on the throwaway server at 390 and 820 against origin/main; at 1440 the three pages
differ only in relative times and the footer's build label.
