# Pull request page: repeated status, thread resolve, diff gutters

Created: 2026-12-14
Category: enhancement
Status: needs-triage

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

- [ ] Each item in Scope done
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 7 re-score): opened by ticket 22.
