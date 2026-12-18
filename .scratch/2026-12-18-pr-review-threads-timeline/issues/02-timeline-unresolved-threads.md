# Unresolved threads in the conversation timeline

Created: 2026-12-18
Category: enhancement
Status: done

Blocked by: 01

Spec: [../spec.md](../spec.md).

## Scope

- `view.UnresolvedThreads(threads, comments, viewerID, pullAuthorID, canWrite)` in `internal/view/viewmodels_pull.go`:
  open threads with a published comment, oldest first, each with path, line, excerpt, starter, replies, outdated and
  `CanResolve` (starter, pull author or writer; never for an anonymous viewer). Unit-tested.
- `PagePullDetail` reads threads and comments once and builds both the per-review lists and the new list
  (`reviewThreadItems` returns both).
- `pull_detail.templ`: a final timeline item on an open pull request, "N unresolved conversations", rows linking to
  `/files#thread-<id>`, Resolve as `hx-post` with a reload and toast.
- `docs/pr-merge.md`: the entry, in the review threads section.

## Acceptance criteria

- [x] An open pull request with unresolved threads ends its timeline with the entry; resolved and pending-only threads
      are absent; merged and closed pull requests have none
- [x] Resolve shows for the starter, the pull author and writers only, and resolving reloads without the thread
- [x] Unit tests for the view-model; page test asserting the entry and its rows
- [x] Checked at 1440, 820 and 390 in light and dark on a throwaway server

## Comments

**Claude, 2026-12-18.** Live on a seeded throwaway server at 1440, 820 and 390 in both themes: the entry ends the
timeline of `brave-relay#2`; the repository owner sees Resolve, the site admin (not a collaborator) does not, matching
the endpoint's `CanWrite`. Resolving thread 1 on `brave-relay#1` posted `…/review_threads/1/resolve` (200), reloaded
with the "Conversation resolved" toast, and the list went from 2 rows to 1.
