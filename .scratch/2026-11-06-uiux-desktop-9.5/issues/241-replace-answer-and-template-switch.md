# Replacing an answer or a template does not say what happens

Created: 2026-12-22
Category: bug
Status: ready-for-agent

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex findings 17 and 29; Claude shard 3 (18) and shard 8
(15). States `discussion-answers`, `w15-discussion-reply-composer`, `w11-issue-template-form`.

## Problem

With an answer marked, every other reply still offers "Mark as answer" and nothing says it replaces the first. The
template buttons over a filled issue body do not say what switching does to edits.

## Scope

- "Replace answer" when one is marked, and "Unmark answer" on the marked reply
- Switching template asks before it drops edits

## Acceptance criteria

- [ ] No edited issue body is lost without a prompt
- [ ] The label matches the effect in both discussion states
- [ ] Mock and real match in both themes
