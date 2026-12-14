# Wayfinding gaps and thin search results

Created: 2026-12-13
Category: enhancement
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-6` | `.worktrees/fix+uiux-polish-wave-6` | — | polish (wave 5 findings) | M | IA +0.2, Features +0.1 |

## Problem

What keeps IA at 8.25 (Claude) and 9.0 (Codex):

1. Repository transfers aren't reachable from the account tabs; the Repositories tab highlights on `/repos/transfers` by
   coincidence (`repo-transfers`).
2. Package storage usage sits under Profile in account and org settings, with no packages destination in the settings
   sidebar (`settings`, `org-settings-admin`; Codex).
3. Search: empty results offer no suggestions or filters; code search shows one matching line without line numbers or
   context; the Activity tab count doesn't match the feed (`search-empty`, `search-code`, `search`).

Shot names refer to the wave 5 capture (spec.md, Comments, 2026-12-13).

## Scope

To be settled at triage: likely a spec, since search depth is its own piece of work. Items 1 and 2 are small and can
ride in a polish PR.

## Comments

2026-12-13 (wave 5 re-score): opened by ticket 22.

2026-12-13 (triage): ready-for-agent for item 2 only. Decisions:

- Item 1, not actioned: `/repos/transfers` is reached from the banner on the account repositories page
  (`account_repos.templ:31`), which shows whenever a transfer is pending, and the Repositories tab is highlighted on it
  on purpose. Nothing to find when nothing is pending.
- Item 2: add a "Packages" section to account and organization settings (`settingsNavLink`) holding the storage line
  and a link to the owner's packages page; remove the line from Profile and General.
- Item 3, search depth, is its own feature: suggestions, code context with line numbers and description highlights.
  Write a spec with `/to-spec` when it's picked up; it isn't part of this ticket.

2026-12-13 (triage): all of 63–70 ship as one branch and one PR, `fix/uiux-polish-wave-6`, a commit per ticket in number order. `Blocked by` is that commit order.

2026-12-14 (implemented): item 2 only, as triaged; items 1 (repo transfers tab) and 3 (search depth) were decided out at triage. Account and organization settings gain a Packages section (nav entry plus `#packages` section, same page and owner check as the other sections) holding the package storage line and a View packages link to `/{owner}?tab=packages`; the line is gone from Profile and General. Settings sections are anchors on one page, so no new routes.
