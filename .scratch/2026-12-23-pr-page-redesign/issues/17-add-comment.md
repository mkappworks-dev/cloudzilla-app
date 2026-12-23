# Add a comment from any tab

Created: 2026-12-23
Category: enhancement
Status: ready-for-agent
Blocked by: 01, 07, 11

Spec: [../spec.md](../spec.md).

## What to build

An Add comment button at the end of the tab row opens the only new-comment box, from any tab. It opens under the
button, or as a bottom sheet on tablets and phones.

## Scope

- The box closes on Escape, a click outside or the button, and keeps the draft, one per pull request.
  `static/markdown-drafts.js` keeps drafts today; use it. The button then reads “Finish comment”.
- Posting from another tab raises the Conversation count and shows “Comment added” with a View link. On Conversation
  it adds the card and scrolls to it.
- Remove the comment box at the bottom of the Conversation page.
- Put the placing code in one script that ticket 18 also uses; `mockups/popdown.js` has the behaviour. The side is
  chosen when the box opens and doesn't change while the page scrolls.
- A signed-out viewer has no button. A failed post keeps the text and shows the error in the box.
- Without JavaScript, the button is a link to a plain form on the Conversation page.

## Acceptance criteria

- [ ] Works on all five tabs at 1440, 820 and 390
- [ ] Focus goes into the box, stays in the bottom sheet, and returns to the button
- [ ] A draft survives a tab switch, a reload and a failed post, and goes once posted
