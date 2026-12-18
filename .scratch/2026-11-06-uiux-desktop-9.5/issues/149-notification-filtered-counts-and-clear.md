# Notifications: a filtered search reads 0 on every tab and offers no Clear

Created: 2026-12-18
Category: bug
Status: done

From the wave 11 re-score (audit.md, "Wave 11 re-score", the list for the next wave): the filtered-search state of
the notifications inbox.

## Problem

The state tabs count only what matches the reason, repository and search text. A search with no hits sets Inbox,
Unread, Read and Saved to 0, which reads as an empty inbox, and the empty state ("No notifications match these
filters.") has no way back but the filter bar.

## Scope

- `NotificationService.ListPage` also returns the unfiltered count per tab when a filter is active.
- While filtered, each tab shows "N/M" (matching of all), with a title and screen-reader text saying so.
- The filtered empty state gets a Clear filters link that keeps the tab and drops reason, repository and text.
- `mockups/notifications.html` shows the filtered state.

## Acceptance criteria

- [x] With a search that matches nothing, the tabs read "0/N" with N the tab's real size
- [x] Unfiltered, the tabs look as before
- [x] The filtered empty state links to the same tab with the filters cleared
- [x] Mock and real match at 1440, 820 and 390 in both themes

## Comments

2026-12-18 (triage): ready-for-agent.

**Claude, 2026-12-18.** Done. `ListPage` fills `All` with a second `tabCounts` pass only when a reason, repository or
text is set. A filtered tab reads "0/31" (title and screen-reader text "0 of 31 match the filters"); the empty state's
Clear filters keeps the tab, Saved included. The wider counts pushed the phone tab strip's grid column past 390, so the
inbox grid is `minmax(0,1fr)` below `md`. Checked `?q=zzzz`, `?reason=mention` and the plain inbox against the mock
(`#q=zzzz`) at 1440, 820 and 390 in both themes.
