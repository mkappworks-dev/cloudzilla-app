# Releases and diffs: Publish changes colour; "−0" in red

Created: 2026-12-22
Category: bug
Status: done

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex findings 34 and 35; Claude shard 8 (19). States
`new-release`, `w11-releases-index`, `w15-release-draft-detail`, `w15-release-publish-dialog`, `w11-wiki-revision`.

## Problem

Publish is neutral on the index and in the dialog but green on the draft. The new-release form is already marked Draft.
A wiki revision shows a red "−0" beside its additions; commits omit it.

## Scope

- One style for Publish everywhere
- Draft marks saved drafts only
- Zero counts are omitted

## Acceptance criteria

- [x] Publish looks the same on all four surfaces
- [x] No diff summary shows "−0"
- [x] Mock and real match in both themes

## Comments

Claude (2026-12-22): Publish release uses the primary button on the draft page and its dialog, as the index and the new form do. The form is
"New release". Only the wiki revision showed a zero count in the app; the compare and new-pull-request mocks did too.
