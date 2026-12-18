# Account lists: Open and Closed on phones

Created: 2026-12-18
Category: bug
Status: done

From the wave 11 re-score (audit.md, "Wave 11 re-score"): Codex finding 1 and a Claude shard (`my-issues`, `my-pulls`,
`my-pulls-tab-count` at 390).

## Problem

The account Issues and Pull requests pages put Open and Closed at the far end of the scope tab strip. At 390 the scope
tabs fill the strip, so the state tabs sit off-screen and closed items look unreachable.

## Scope

- `accountListTabs`: below `sm` the in-strip Open and Closed are hidden and render as a second tab row of their own
  (`accountStateTabs`, shared by both rows); from `sm` up nothing changes.
- `mockups/my_issues.html` and `my_pulls.html` carry the same second row, and their scripts style and handle both.

## Acceptance criteria

- [x] At 390 Open and Closed show under the scope tabs with the current one marked, in both themes
- [x] At 820 and 1440 the tab strip is unchanged
- [x] Mock and real match

## Comments

2026-12-18 (triage): ready-for-agent.

**Claude, 2026-12-18.** Checked `/issues?q=assignee:@me` and `/pulls` on the throwaway server; at 1440 both match
origin/main except the footer's build label.
