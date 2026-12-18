# Without JavaScript: controls that do nothing

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 12 re-score (audit.md, "Wave 12 re-score"): Codex findings 70 and 71; Claude shard 6 finding 3. States `w11-nojs-header`, `w11-nojs-issue`, `w11-nojs-gist`, `w12-nojs-pull`.

## Problem

With JavaScript off the composer keeps its Markdown toolbar, Preview tab and "drop files to attach" hint, gists keep Copy buttons, and the header keeps shortcut prompts. None works. The no-JavaScript sign-out is a small unlabelled red-outlined icon that reads as an alert.

## Scope

- Script-only controls render hidden and are revealed by script (or sit in a `<noscript>`-aware wrapper)
- The no-JavaScript sign-out gets a visible "Sign out" label

## Acceptance criteria

- [ ] With JavaScript off none of those controls shows, at 1440 and 390 in both themes
- [ ] With JavaScript on nothing changes
