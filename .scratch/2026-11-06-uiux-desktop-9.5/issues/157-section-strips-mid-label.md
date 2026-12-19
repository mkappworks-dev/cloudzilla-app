# Section strips cut the label before the current one

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 12 re-score (audit.md, "Wave 12 re-score"): Codex finding 11; Claude shards 1 (finding 5), 2 (finding 8), 3 (finding 7) and 4 (finding 8). States `account-settings`, `repo-settings`, `org-settings`, `admin-settings`, `attention`, `my-pulls` and the repository and org tab bars at 820 and 390.

## Problem

Ticket 139 scrolls the current tab into view, but the strip then starts mid-word ("ettings", "ussions", "Collaborat…") with no fade or arrow, and settings pages stack two such strips (the repository tabs and the settings sections), so the Danger Zone entries read as ordinary tabs.

## Scope

- Scroll the current tab so the previous label starts whole, and show an edge fade on any side with hidden tabs
- Below `md` the settings sections become one labelled section picker (a `<select>` or a "Section" menu) instead of a second strip, with destructive sections grouped last

## Acceptance criteria

- [ ] At 820 and 390 no strip starts or ends mid-word without a fade, in both themes
- [ ] Settings pages at 390 show one strip plus a section picker naming the current section
- [ ] Works without JavaScript (the picker falls back to links); mock and real match
