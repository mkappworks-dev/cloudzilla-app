# Review dialog: the browser bubble covers the summary rule

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 12 re-score (audit.md, "Wave 12 re-score"): Codex finding 3 and Claude shard 6 finding 1 (`w12-review-dialog-rejected`, all widths, both themes).

## Problem

Submitting the review dialog with Comment selected and an empty summary now shows the inline red rule (#420), but the summary textarea is also `required`, so Chromium draws its own "Please fill out this field" bubble on top of it. Two errors appear at once, the bubble covers the rule and the Comment label, and the textarea gets no invalid border.

## Scope

- The review form validates the summary itself (`novalidate`, or no `required` when the inline rule handles it), so only the inline rule shows
- The summary field gets `aria-invalid` and the invalid border while the rule shows, and focus stays on it

## Acceptance criteria

- [ ] An empty Comment submit shows one error, the inline rule, at 1440, 820 and 390 in both themes
- [ ] Approve and Request changes with an empty summary still submit
- [ ] Mock and real match
