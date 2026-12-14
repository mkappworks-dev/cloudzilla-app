# Pull request page: repeated status, thread resolve, diff gutters

Created: 2026-12-14
Category: enhancement
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/pr-and-run-page-polish` | `.worktrees/fix+pr-and-run-page-polish` | — | polish (wave 7 findings) | M | Visual +0.1, Interaction +0.2, A11y +0.1 |

## Problem

1. A pull request states the same fact up to three times: header BLOCKED strip, banner, and a row ("no conflicts" twice on #3); Update branch sits as a peer of Squash and merge; Ready for review stays a solid green primary on a draft with conflicts (`pull`, `pull-draft-conflicts`; both).
2. Inline review threads show only "…" and a Reply box: no Resolve button or resolved state; the linked thread's 2px black ring is heavy (`pull-unresolved-link-viewport`; both).
3. The unified diff has one gutter and no visible add-comment affordance; the "-0" is noise (`pull-files`; both). The "Viewed" checkbox state is weak (Codex 11).
4. Green readiness doesn't say no checks are configured; Update branch doesn't say merge or rebase (`pull`, `pull-behind`; Codex). "Review changes" shows though you can't approve your own pull request (Claude).

Shot names refer to the wave 7 capture (spec.md, Comments, 2026-12-14).

## Scope

- One status line per fact; disable or warn on Ready for review while conflicts exist.
- A Resolve conversation button and a resolved state on each thread.
- Old and new gutters, a "+" on row focus, expand-hunk controls, hide "-0".
- "No checks configured" in the readiness area; one line on what Update branch does; hide Review changes when it can't approve.

## Acceptance criteria

- [x] Each item in Scope done
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 7 re-score): opened by ticket 22.

2026-12-14 (implemented): The conversation tab no longer shows the header BLOCKED strip (the merge box is right below
it); other tabs keep it. The Ready-to-merge subtitle and the conflicts subtitle no longer restate the "no conflicts" /
"conflicts" row. Update branch moved from the footer into the "behind" row, with a line saying it merges the base into
the head. A draft with conflicts gets a neutral Ready for review plus "It can't merge until the conflicts are
resolved" (warn, not disabled: marking ready is still allowed). "No checks configured for this repository" shows when
no check ran and none is required. Review changes is hidden from the pull request's author unless a review is pending
(Files tab button and the Conversation prompt, which keeps its explanatory text). Threads already had a Resolve button
for the starter, author and writers; it now reads "Resolve conversation", resolved threads show "Resolved by X" inside
the expanded card, and the linked-thread ring is 1px `ring-ring` instead of 2px primary. The unified diff has old and
new gutters, `-0`/`+0` are hidden in the summary, file headers and compare page, and the Viewed label turns green via
`has-checked`. The "+" already appears on row hover and focus; it now also has a `title`. Not done: expand-hunk
controls need an endpoint that reads context lines outside the hunks, a new feature beyond a polish ticket; left for a
follow-up.

2026-12-14 (expand-hunk follow-up, `fix/wave-8-followups`): Both diff layouts on the Files tab now put an expander row
where unchanged lines are hidden: above a hunk (in place of its header row) and after the last hunk. A gap of 20 lines
or fewer shows one "Show N hidden lines" button; a longer one reveals 20 at a time upward from the hunk below and, between
two hunks, downward from the hunk above. `GET /fragments/{owner}/{repo}/pulls/{number}/expand` reads the lines at the
pull request's head through `CodeService.ContextLines`, after the repo's `CanRead` check, and answers 409 when the file
there is no longer the blob the page rendered. Expanded lines carry no "+" comment button.
