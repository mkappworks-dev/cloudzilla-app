# PR review threads, viewed files and blocker summary

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent
Blocked by: —

Spec: [../../2026-12-11-pr-review-threads/spec.md](../../2026-12-11-pr-review-threads/spec.md). The work is tickets 01–09
there, in one PR on this ticket's branch. Set this ticket to `done` when they are.

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `feat/pr-review-threads` | `.worktrees/feat+pr-review-threads` | `feat(pulls): review threads, viewed files and a blocker summary on every tab` | polish (wave 3 re-score) | L | Features +0.4, Interaction +0.3, IA +0.1 |

## Problem

Found by the wave 3 re-score.

1. Inline review comments cannot be replied to or resolved; files have no Viewed checkbox (Claude; `pull-*-files`).
2. Line comments post as they are written; a reviewer cannot hold them and publish them with the verdict (Codex; `review-dialog-conversation`).
3. The only per-comment control is a bare "×" (its accessible name is "Delete comment", but sighted users can't tell delete from hide or resolve) (Codex, Claude).
4. A faint add-comment "+" sits on every gutter line, context lines included, so unchanged lines read as additions (Claude; `pull-owner-open-files`).
5. The Files, Commits and Checks tabs drop the conflict and changes-requested summary that Conversation shows (Codex; `pull-conflicts-files`, `pull-changes-requested-files`).

## Scope

- Needs `/grill-with-docs` and `/to-spec`: pending review comments change the review model (`docs/pr-merge.md`, `pull_reviews`).
- Threads: reply and resolve; per-file Viewed with a progress count.
- A labelled delete inside an overflow menu, with confirmation; the gutter "+" only on row hover or focus.
- A compact blocker strip in the PR header shared by all tabs, linking to the reviews, checks or conflict guidance.

## Files

- `internal/view/components/diff_table.templ`, `review_dialog.templ`, `fragments/line_comments.templ`, `fragments/pull_chrome.templ`
- pull review handlers, services and stores; a migration for pending comments and resolved threads
- `mockups/pr_files.html`, `pull_detail.html`

## Acceptance criteria

- [ ] Threads can be replied to and resolved
- [ ] Files can be marked viewed
- [ ] Line comments can be held and submitted with the review
- [ ] Every PR tab shows the merge blockers
- [ ] Mocks updated, light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-11 (wave 3 re-score): opened by ticket 22; ready-for-human: needs `/grill-with-docs` and `/to-spec` first.

2026-12-11 (spec session): specced in `2026-12-11-pr-review-threads`; the scope grew to include outdated threads,
review notifications and webhook, and review threads on the Conversation tab. Ready for agent.
