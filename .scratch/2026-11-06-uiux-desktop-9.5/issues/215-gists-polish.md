# Gists: Forks looks disabled, repeated asides, chip colours

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex finding 65; Claude shard 2 (findings 30–32), shard 4 (36), shard 5 (29) and shard 6 (29). States `gists`, `gist`, `new-gist`, `new-gist-footer`, `new-gist-markdown`, `w11-nojs-gist`.

## Problem

"Forks 0" is a greyed button that reads as broken. "About gists" and "Good to know" repeat the field hints ("Private gists are visible only to you") and fall below Create on phones. Language chips are outlined for some languages and filled for others. Edit and Delete sit side by side.

## Scope

- Show forks as text or a link
- Keep each hint in one place and the aside short
- One chip style
- Move Delete into a menu or apart from Edit

## Acceptance criteria

- [ ] No control looks disabled without a reason
- [ ] Mock and real match in both themes
