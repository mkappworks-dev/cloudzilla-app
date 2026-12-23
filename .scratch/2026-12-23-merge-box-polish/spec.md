# Merge box polish

Created: 2026-12-23
Category: enhancement
Status: ready-for-agent

The design is `mockups/pr.html` in its merge box states (`#merge=needs`, `checks-pending`, `failing`, `rules`, `auto`,
`conflicts`). Where this text and the mock disagree, the mock wins. One PR on `feat/merge-box-polish`, one commit per
ticket.

## Problem Statement

The merge box says what state a pull request is in, but often not what to do about it.

- Blocker rows are plain text. Required checks are only counted, and "Waiting on checks" has no way to the Checks tab.
  Optional unresolved threads get a link, but blocking ones don't.
- "Enable auto-merge" is the same solid green button as merging.
- The header repeats the first row word for word.
- Turning auto-merge on leaves the header on an amber "Review required"; only small grey footer text changes.
- On a phone the auto-merge label breaks into two columns and Close pull request sits alone at the right.
- A conflict lists up to ten files before the steps that resolve it.

## Solution

Keep the box's structure and states. Rows link to where they are fixed, the header says what has to happen next, waiting
for auto-merge has its own look, and the phone footer and the conflict list are tidied.

## User Stories

1. As an author, I want each failing required check named and linked, so that I can open its log in one click.
2. As an author, I want to see which required checks are still running or never reported, so that I know what I am
   waiting for.
3. As an author, I want the required checks row to link to Checks, so that I can see all of them.
4. As an author with many required checks, I want the names capped, so that the box stays short.
5. As a writer, I want blocking unresolved conversations to link to the first one, so that I can resolve them.
6. As a writer, I want an unverified commit linked, so that I can see which one to sign.
7. As a writer with several unverified commits, I want a link to the Commits tab, so that I can find them.
8. As a writer, I want Enable auto-merge to look different from merging, so that I don't mistake one for the other.
9. As a reader, I want the header to say what is still needed, so that I don't read the same sentence twice.
10. As a reader, I want the header to name everything still needed, so that it never promises a merge too early.
11. As a writer, I want the header to say that auto-merge is on and what it waits for, so that I can stop watching.
12. As a viewer without write access, I want to see that auto-merge is on, so that I don't ask someone to merge.
13. As a writer whose armed pull request has conflicts, failing checks or requested changes, I want the header to stay
    red, so that I know auto-merge won't get there by itself.
14. As a phone user, I want the footer buttons at full width in one column, so that they are easy to read and tap.
15. As a screen reader user on a phone, I want the auto-merge button to name its strategy, so that I know what I enable.
16. As an author with conflicts, I want three files and a way to see the rest, so that the steps stay in view.

## Implementation Decisions

- The box's states, their order and the merge rules don't change.
- The box's data gets the required checks that hold the merge back: name, state, description and link, failing ones
  first, five at most and a count of the rest. A check that hasn't reported says "Not reported yet". Its link is the
  status's target, sanitized because an outside system sets it, or the Checks tab.
- Only the page's own box loads the names. The other tabs' blocker list doesn't need them.
- A rule block may carry the part of its label to link and where to. The rules service returns the unverified commits.
- Missing approvals, code owner approval and the merge list stay plain text: no single page fixes them.
- "It can merge after …" lists every missing approval, check and branch requirement, and the member below that blocks.
- An armed pull request gets the waiting header only when nothing needs a person to fix it. With conflicts, a restack,
  requested changes or failing checks, the header stays as it is and the footer says auto-merge is on.
- The merge list rule depends on who is looking, so the waiting header leaves it out.
- One extra conflicting file is shown, not folded.

## Testing Decisions

Two seams, both existing. Tests read the rendered text and links, not the data behind them.

- **The rendered merge box component** covers states, wording, links, the button and the fold. Prior art: the merge box
  component tests.
- **The Overview page through the router** covers what the component can't: that check names, targets and commit links
  reach the box from the database and git. Prior art: the Stack page tests.

Spacing and the phone layout are checked by eye against the mock in light and dark.

## Out of Scope

- New states or merge rules, and the merge confirmation dialog.
- The header's Blocked list on the other tabs.
- Asking for a review from the box.
