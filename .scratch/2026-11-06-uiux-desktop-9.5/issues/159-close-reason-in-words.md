# "Not planned" never appears in words

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 12 re-score (audit.md, "Wave 12 re-score"): Codex finding 40; Claude shards 1 (finding 7) and 5 (finding 3). States `w11-issue-not-planned`, `w11-issues-closed-reason`, `w11-issues-closed-hint`, `issue-closed`.

## Problem

The close dialog distinguishes completed from not planned, but the list shows only an icon (grey on the list, red in the timeline) and the header a red "Closed" pill, so a reader cannot tell which without decoding colour.

## Scope

- The issue header pill reads "Closed · not planned" or "Closed · completed"
- The timeline event says "closed this as not planned"
- List rows carry the reason as text or an accessible label beside the icon, and the icon colour is consistent between list and timeline

## Acceptance criteria

- [ ] Both reasons are readable in words on list, header and timeline in both themes
- [ ] The icon is not the only carrier of the reason (screen reader text included)
- [ ] Mock and real match
