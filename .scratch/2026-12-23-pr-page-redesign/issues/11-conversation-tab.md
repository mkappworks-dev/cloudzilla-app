# Conversation tab with Unresolved and Resolved groups

Created: 2026-12-23
Category: enhancement
Status: ready-for-agent
Blocked by: 04, 10

Spec: [../spec.md](../spec.md).

## What to build

Conversation answers one question: what still needs an answer. It holds two groups, Unresolved and Resolved. Each
conversation is a row showing who, where and its opening words, and opens in place.

## Scope

- Unresolved lists general comments and review summaries first, then conversations on code. One sort menu serves both
  groups and replaces the All / Comments / History filter, whose history moves to Overview in ticket 12.
- A folded row shows the name or the file and line, its tags (Suggested change, Outdated, Changes requested,
  Reopened), two lines of the first comment, and the reply count with the last reply's date. No replies shows no
  count.
- An open code card has View in files, the code in its own box with the commented line marked, then the comments along
  a thread line. Text wraps at about 100 characters.
- Everything starts folded. A link to a comment (`#comment-<id>`, `#thread-<id>`) opens its card. “Expand all” opens
  the rest.
- Resolving moves the card to Resolved with the resolver's name, without a page load.
- Merged and closed pull requests show both groups too.
- Without JavaScript the rows are `<details>` elements, so everything can still be read.

## Acceptance criteria

- [ ] No comment, summary or thread the viewer may see is missing, and another person's pending comment never shows
- [ ] Resolve, unresolve, reply, edit and delete update the groups, the tab count and Overview's count in place
- [ ] Old links from notifications and mail open the right card
- [ ] Checked with 0, 1 and 60 conversations
