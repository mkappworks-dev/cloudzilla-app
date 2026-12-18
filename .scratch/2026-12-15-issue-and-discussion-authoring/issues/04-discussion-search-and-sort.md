# Discussion search and sort

Created: 2026-12-15
Category: enhancement
Status: done

Spec: [../spec.md](../spec.md).

## Scope

- `listquery`: add `KeyCategory` (`category:<name>`, matched case-insensitively against the category list; an unknown
  name stays free text, so the handler resolves it) and the `answered` state. `author:`, `label:`, `sort:` and free text
  already parse. `String()` places `category:` after `is:`. The discussion list reads `q` through `FromValues`, with the
  old `?state=` and `?category=<id>` as aliases folded into `q` and a redirect to the canonical URL.
- `store.DiscussionListFilter` gains `Text` (case-insensitive substring over title and body, escaping `%` and `_`),
  `AuthorName`, `LabelIDs` (AND, via `discussion_labels`) and `Sort`. Sorts: `newest` (default), `oldest`, `updated`
  (`updated_at`) and `comments` (reply count, then newest). `Counts` and the category pills keep ignoring text.
- `DiscussionStore.CreateReply` bumps `discussions.updated_at` in the same statement or transaction, so `updated` means
  last activity.
- `PageDiscussions` renders `components.ListFilterBar` between the state tabs and the list, placeholder `Search or
  filter, e.g. tracing category:ideas author:daisy`, with Author, Label and Sort menus, removable chips, a result count
  and Clear filters; the title matches are highlighted with `components.Highlight`. Category pills and state tabs build
  their links with `Query.With`/`Without`, so they keep the rest of `q`.
- Empty state under a filter: "No <state> discussions match these filters." plus Clear filters.
- Standing mock: `discussions.html` (`?q=`), `COVERAGE.md`. Docs: link `docs/list-pattern.md` if it exists;
  `docs/htmx-patterns.md` is unchanged.

## Acceptance criteria

- [x] Free text, `category:`, `author:`, `label:`, `is:answered|closed` and each sort work singly and together, in SQL
      and across pages; a `%` or `_` in the text matches literally
- [x] `sort:updated` moves a discussion up when someone replies; `sort:comments` orders by reply count
- [x] Works without JavaScript; back/forward and shared URLs reproduce the view; the old `?state=` and `?category=` URLs
      still resolve
- [x] Standing mock updated; verified at 1440 in light and dark
- [x] The search and `comments` sort are timed on a repository with thousands of discussions against the unfiltered list
- [x] `npm run fmt:check` passes

## Comments

**Claude, 2026-12-15:** Review follow-up: `is:answered` and `category:` are discussion qualifiers, so the issue and pull
request lists (repository and account) now drop them with "applies to discussions" notices rather than dropping them
silently or calling `is:answered` a notification state.
