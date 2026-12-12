# 41: Team mentions: autocomplete, link and notify

Created: 2026-12-12
Category: enhancement
Status: done

Spec: [spec.md](../spec.md) (follow-up to ticket 23, unblocked by ticket 37)

Type: gap · Effort: M · Evidence: verified in code

## Evidence

- Ticket 23 struck "Team mentions included once teams resolve in pickers" while it waited on ticket 37, now done
- `static/markdown-suggest.js` suggests users only, and its token pattern stops at `/`, so `@acme/co` never queries
- `service.MentionRegex` is `@([A-Za-z0-9_-]+)`: `@acme/core` renders as a link `@acme` → `/acme` and plain `/core`
- `CommentService.processMentions` looks `acme` up as a username, finds none, and notifies nobody

## User impact

Orgs organise people into teams, but nobody can ping one: typing `@acme/core` looks like a mention, links to the org,
and silently tells no one.

## What to build

- [x] After `@`, the editor suggests `org/team` for the teams of the repository's organization, only when the viewer is
      an org member (the rule that hides teams from outsiders); user suggestions and keyboard behaviour are unchanged
- [x] `@org/team` renders as a link to the team page when the viewer can see that team; otherwise it renders exactly as
      before, so outsiders learn nothing about a team's existence
- [x] A new comment mentioning `@org/team` sends a `mention` notification to each team member who can read the repo,
      once per person even when also mentioned by name, skipping the author; the author must be an org member, or the
      token falls back to a plain user mention of `org`
- [x] Tests cover the endpoint's team results and their visibility, rendering, and the notification fan-out
- [x] `docs/notifications.md` and `docs/organizations.md` describe team mentions

## Comments

2026-12-12 (Claude): The brief scoped this to autocomplete. A team mention neither renders nor notifies today, so
suggesting one would teach people a mention that reaches no one. The maintainer chose autocomplete, rendering and
notification in one ticket.

2026-12-12 (Claude): `TeamService.Suggest` feeds a `teams` list into `/search/palette?format=json` in `people` mode on an
org repo, and `markdown-suggest.js` lets the `@` token carry one slash, so `@acme/co` keeps querying. Team rows reuse the
user row markup, so the listbox and its mock are unchanged. `MentionRegex` now captures an optional `/team`;
`TeamService.ResolveMention` decides both the link (for the viewer) and the fan-out (for the author), and anything it
can't resolve renders and notifies exactly as before. Checked live at 1440 in light and dark on a seeded server: the
listbox suggests the team, Enter inserts it, the comment links it, and both readable members got one `mention` each.
