# Review dialog: "A comment needs a summary." shows before any action

Created: 2026-12-18
Category: bug
Status: done

From the wave 11 re-score (audit.md, "Wave 11 re-score", the list for the next wave): the review dialog on pull
request files.

## Problem

With Comment selected and no pending comments, the dialog opens with "A comment needs a summary." under the empty
summary. It reads as an error before the reviewer has done anything.

## Scope

- `components/review_dialog.templ`: the rule shows only after a submit is rejected, in the destructive colour, as
  Request changes already does. "A summary is optional while you have pending comments." stays visible.
- The mock of the review dialog matches.

## Acceptance criteria

- [x] Opening the dialog shows no summary hint when nothing is pending
- [x] Submitting a comment with no summary shows "A comment needs a summary." in red
- [x] Mock and real match at 1440, 820 and 390 in both themes

## Comments

2026-12-18 (triage): ready-for-agent.

**Claude, 2026-12-18.** Done. The hint's `x-show` is `rejected || (state === 'commented' && pending > 0)`, so the
rules for Comment and Request changes appear only after the browser rejects the empty summary, in red, and clear when
the reviewer types or switches. `mockups/pr.html` and `pr_files.html` share the rule. Checked the open dialog and a
rejected submit on the throwaway server and `pr_files.html` at 1440, 820 and 390 in both themes.
