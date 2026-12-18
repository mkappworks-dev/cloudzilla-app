# Issue and discussion authoring

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent

Parent: "Feature gaps" 7 ("issue templates and a Closed-as-not-planned reason", "discussion search and threading") in
the wave 10 re-score of [the UI/UX audit](../2026-11-06-uiux-desktop-9.5/audit.md). Docs to read first:
[notifications](../../docs/notifications.md), [htmx-patterns](../../docs/htmx-patterns.md). Vocabulary:
[GLOSSARY.md](../../GLOSSARY.md). Related: [list-filtering-and-triage](../2026-12-15-list-filtering-and-triage/spec.md)
(in flight; see Overlap).

Design: layouts are mocked in `mockups/` (`issues_closed.html`, `issue_detail_closed.html?reason=not_planned`,
`issue_new.html?chooser=1&config=1`, `discussions.html?q=tracing+sort:comments`, `discussion_detail.html`), checked at
1440 in light and dark. The standing mocks lead the code until the tickets land; each ticket's PR keeps its mock and the
page in step.

| Branch | Worktree | PR title |
| --- | --- | --- |
| `feat/issue-and-discussion-authoring` | `.worktrees/feat+issue-and-discussion-authoring` | `feat(issues,discussions): close reason, template config, discussion search and threads` |

One PR for every ticket below. Each ticket is one or more commits on the branch; tick its criteria and set
`Status: done` in the commit that finishes it.

## Problem Statement

The audit lists "issue templates", "Closed as not planned", "discussion search" and "discussion threading" as gaps.
Rereading the code on 2026-12-15 shows more is built than the audit assumed, so this spec covers what remains:

- **Issue templates already ship.** `CodeService.GetIssueTemplates` reads `.github/ISSUE_TEMPLATE/*.md` (front matter
  `name`, `about`, `title`, `labels`, `assignees`), `/issues/new` shows a chooser and presets the form. Left over: no
  `config.yml`, so a repository cannot turn blank issues off or point people at chat or Discussions first.
- **A close reason is half built.** Migration 165 stores `issue_events.reason`, `PATCH .../issues/{n}` takes
  `reason: completed|not_planned`, the close dialog asks for it and the timeline says "closed this as not planned".
  Left over: the reason lives only on the event, so nothing else can read it. The list row icon and the header badge
  are the same for both reasons, the list cannot be filtered by it, and the issue JSON does not carry it.
- **Discussions have no search and no sort.** The list takes a category and a state tab and always sorts newest first.
- **Discussion replies are flat.** `discussion_replies.parent_id` exists and `POST .../replies` accepts it, but the
  service does not validate it and the page ignores it, so a reply to a reply reads as a new top-level reply.

## Solution

Four changes, each reusing a piece that exists:

1. **Close reason on the issue.** `issues.close_reason` (`completed` or `not_planned`, empty while open) is written in
   the same transaction as the close event, so lists read it without joining events. The row icon, the meta line, the
   header badge and the timeline icon tell the two apart; `close:not_planned` filters the list; the API returns it.
2. **Template config.** `.github/ISSUE_TEMPLATE/config.yml` supports `blank_issues_enabled` and `contact_links`, drawn on
   the chooser.
3. **Discussion search and sort.** The discussion list moves onto `listquery` and `components.ListFilterBar`, the same
   bar the issue and pull request lists use: free text over title and body, `category:`, `author:`, `label:`, `is:` for
   the state, and `sort:`.
4. **Threaded replies.** A reply to a reply nests one level under its top-level reply, with a per-thread Reply form and
   a Hide/Show toggle.

## Decisions (settled by default on 2026-12-15, no maintainer answer was needed; reopen any that is wrong)

- **Close reason is stored on the issue, not derived.** Deriving it from the latest event would cost a join or lateral
  per list row. `issues.close_reason` is `completed` or `not_planned` while closed and NULL while open. A close with no
  reason (the API without `reason`, a closing keyword in a merged PR or a pushed commit) stores `completed`, matching
  how the timeline already reads it. Reopen clears it. The migration backfills closed issues from their latest `closed`
  event, `completed` where there is none.
- **Completed looks as it does today; only not planned changes.** Not planned draws a circle with a slash in the muted
  colour, a "closed as not planned" verb in the meta line, a "Closed · not planned" muted header badge and a muted
  timeline icon. The shape carries the difference (not colour alone), and the icon gets `role="img"` and a label.
- **The qualifier is `close:completed|not_planned`.** `reason:` is taken: the in-flight list spec uses it for
  notification reasons in the same parser. There is no menu; the qualifier is typed, and the search placeholder on the
  closed tab hints it.
- **Bulk close and the composer's close button are unchanged.** They do not ask for a reason and store `completed`.
  Only the close dialog asks, as today.
- **YAML issue forms are out of scope.** `.github/ISSUE_TEMPLATE/*.yml` forms need a form renderer and a Markdown
  composer for the answers; that is its own spec. Files that are not `.md` and not `config.yml` stay ignored.
- **`blank_issues_enabled: false` hides the blank option, it does not forbid the API.** `/issues/new?blank=1` falls back
  to the chooser when templates exist; `POST` and the JSON API still create blank issues, as `cz` and scripts need.
  Contact links open in a new tab with `rel="noopener noreferrer"`; only `http` and `https` URLs are drawn.
- **Discussions search matches title and body, not replies.** Replies would need a join per row and rank poorly. Revisit
  if asked for.
- **Discussion sorts reuse `listquery`'s existing values.** `newest` (default), `oldest`, `updated` (last activity) and
  `comments` (most replies). Last activity needs `discussions.updated_at` bumped when a reply lands (it is not today).
- **Category stays as pills.** The pills map to `category:<name>` in `q`; the state tabs map to `is:`. `is:answered` is a
  new state beside `open` and `closed`. Author and Label menus follow the issue list.
- **Threads are one level deep.** A reply to a nested reply is stored under the same top-level reply and shows "replied
  to <name>", as GitHub does. The service rewrites `parent_id` to the root, so the store never holds depth 2.
- **Only top-level replies can be marked as the answer.** A thread is read from its root down.
- **Deleting a top-level reply deletes its thread** (`ON DELETE CASCADE` already says so); the delete confirmation says
  how many replies go with it. There is no reply delete UI today, so this applies only if one is added.
- **Notifications need no new rule.** Posting a reply auto-subscribes its author, so a parent reply's author is already
  a subscriber and gets `discussion_reply` through the existing subscriber path; a muted thread stays muted. Document it
  in `docs/notifications.md`.
- **Out of scope**: YAML issue forms, close reasons on pull requests, a Reopen reason, discussion close and reopen,
  searching reply bodies, collapsing nested replies individually, template editing in the browser.

## Overlap with `feat/list-filtering-and-triage`

Both specs edit `internal/listquery/listquery.go`. That spec adds `ready` and `saved` states and the `ci` and `reason`
keys; this one adds the `answered` state and the `category` and `close` keys. The parser, `String()` and `Without` are
the only shared lines, so whichever lands second rebases over a mechanical conflict. Nothing here needs code from that
spec, so no ticket is blocked on it. When its `docs/list-pattern.md` exists, ticket 04 links to it instead of
duplicating the pattern.

## Design

- `internal/db/migrations/166_issue_close_reason.sql`: `ALTER TABLE issues ADD COLUMN close_reason TEXT`, plus the
  backfill. Use the next free number at implementation time; the in-flight spec also adds a migration.
- `IssueEventStore.SetState` sets `issues.close_reason` in its existing transaction; `model.Issue.CloseReason` is
  `json:"close_reason,omitempty"`.
- `components.IssueListRowData` gains `CloseReason`; `issueStateIcon` takes it.
- `listquery`: `KeyCategory`, `KeyClose`; `answered` joins the valid states; `store.ListFilter` gains `CloseReason`;
  `store.DiscussionListFilter` gains `Text`, `AuthorName`, `LabelIDs`, `Sort`.
- `CodeService.GetIssueTemplateConfig` returns `{BlankIssuesEnabled bool, ContactLinks []{Name, URL, About}}`, parsed
  with `go.yaml.in/yaml/v3`; a missing or malformed file reads as the defaults (blank enabled, no links).
- `DiscussionService.CreateReply` validates the parent (same discussion) and re-parents to the root. The handler
  groups replies into `view.DiscussionThread{Root, Replies}`; the reply fragment returned by `POST .../replies` swaps
  into its thread, or appends a new thread.
- Migrations as shipped: `167_issue_close_reason.sql` (column and backfill), `168_discussion_reply_to.sql`
  (`discussion_replies.reply_to_id`, `ON DELETE SET NULL`, and lifting any depth-2 rows under their root with the old
  parent kept as `reply_to_id`), `169_issue_close_reason_check.sql` (`CHECK (close_reason IN ('completed',
  'not_planned'))`, NULL allowed).

## Tickets

1. `01-issue-close-reason-column` — migration, store, model, API field, glossary. No UI.
2. `02-close-reason-display-and-filter` — row icon and verb, header badge, timeline icon, `close:` filter. Blocked by 01.
3. `03-issue-template-config` — `config.yml`: blank issues off, contact links on the chooser.
4. `04-discussion-search-and-sort` — `listquery` and `ListFilterBar` on the discussion list.
5. `05-discussion-threaded-replies` — one-level threads, per-thread Reply, answer on top-level only.

## Verification

Per ticket, on a throwaway server (seed with `cloudzilla seed`; sign in as the seed superadmin). Lists tested with and
without JavaScript, back/forward and shared URLs. Checked at 1440 in light and dark, the mocks and the real pages. The
discussion search and the `comments` sort run against a repository with thousands of discussions with the large-repo
harness, and the migration backfill against a copy of the seeded database.
