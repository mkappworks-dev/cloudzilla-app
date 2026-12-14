# The bell and the pull request tab count something other than the page they open

Created: 2026-12-14
Category: enhancement
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-9-search-and-counts` | `.worktrees/fix+wave-9-search-and-counts` | — | polish (wave 9 findings) | S | IA +0.1, Content +0.1 |

## Problem

Ticket 81 aligned the counts that disagreed across screens; two remain.

1. The header bell reads "99+" while the inbox it opens says "75 unread" with Unread 75 (`notifications`, every page's
   header). The bell is `NotificationStore.CountUnread`, which counts unread notification rows (264 for siteadmin on
   the seed); the inbox counts unread threads. Wave 7 had the same gap (99+ against 81 unread).
2. The repository's Pull requests tab reads 3, and the list it opens shows Open 1 and Draft 2 (`pulls`). The tab counts
   open including drafts; the list's Open tab excludes them.

## Scope

- Make the bell count what the inbox calls unread (threads), or label the inbox count the same way the bell counts.
  Threads is the number a user can act on.
- Make the Pull requests tab and the list agree: either the list's Open tab includes drafts with Draft as a filter, or
  the tab counts what Open shows. Say which in the PR, and do the same for the account Pull requests page if it has the
  same split.

## Acceptance criteria

- [x] The bell number equals the inbox's unread count for the same user (up to the 99+ cap)
- [x] The repository Pull requests tab number appears on the list it opens
- [x] `shell.js` and `pulls.html` in `mockups/` follow, checked at 1440 in light and dark

## Verification

Seeded throwaway server as siteadmin: bell against `/notifications`, and `swift-tracker`'s tab against its list.

## Comments

2026-12-14 (wave 9 re-score): opened by ticket 22. Wave 7's notes listed "the Inbox and Unread counts" as not bugs;
that was the inbox's own two numbers, which agree. This is the bell against the inbox.

2026-12-14 (implemented): the bell now counts threads. `NotificationStore.CountUnread` is `CountThreads` with the Unread
filter, the number the inbox shows, so the two agree by construction (seeded siteadmin: bell 36, inbox 36 unread; it was
99+ against 75 on the earlier seed). For the Pull requests tab I took the second option: `PullStore.CountOpen` skips
drafts, so the tab matches the list's Open tab and Draft keeps its own tab; the alternative would have meant reshaping the
list's Open filter and its counts. The account Pull requests page has no such split (its Open tab includes drafts and its
counts do too), so it is unchanged. On the seed `ines-novak/frosty-harbor` (1 open, 1 draft): tab 1, Open 1, Draft 1.
Mocks: `mockups/shell.js` bell reads 8 (the mock inbox's Unread) and the repo Pull requests tab reads 3 (`pulls.html`
Open); both checked at 1440 in light and dark. `notifications.html` had an unescaped `''` in a JS string that broke its
script, which left the mock inbox empty; fixed so the bell could be checked against it.
