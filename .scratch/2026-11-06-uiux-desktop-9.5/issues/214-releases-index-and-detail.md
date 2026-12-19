# Releases: "0 attached files", tag repeated, draft actions

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex findings 63 and 64; Claude shard 2 (findings 26 and 27), shard 4 (9 and 10) and shard 6 (13–15). States `releases`, `release`, `repo-releases`, `w11-releases-index`, `w11-nojs-header`.

## Problem

Every card says "0 attached files" beside an available source ZIP. The detail repeats v1.0.0 as title, tag chip and sidebar tag. A draft card has no Edit or Publish, and the repository About card shows a draft as "Released 5 minutes ago". The Versions disclosure uses the native triangle.

## Scope

- Hide the zero count and list source archives
- Show the tag chip only when it differs from the title
- Drafts show Edit and Publish and never feature as released
- Use the shared chevron

## Acceptance criteria

- [ ] No release reads "0 attached files"
- [ ] A draft never reads as released
- [ ] Mock and real match in both themes
