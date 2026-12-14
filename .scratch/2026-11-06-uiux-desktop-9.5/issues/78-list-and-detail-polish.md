# Milestones, releases, pagers and board cards

Created: 2026-12-14
Category: enhancement
Status: needs-triage

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-7` | `.worktrees/fix+uiux-polish-wave-7` | — | polish (wave 6 findings) | M | Visual +0.1, IA +0.1, Content +0.1 |

## Problem

Smaller list and detail issues (wave 6):

1. Milestones are listed newest first (`ORDER BY m.created_at DESC`, `milestone_store.go:54`), not by due date, and
   each card says progress twice ("0 / 2 issues closed" and "0% complete · 0 closed · 2 open")
   (`repo-milestones`; Claude).
2. A release body's `h2` ("Changes") renders larger than the release's own title in the list (`repo-releases`;
   Claude).
3. Topic and activity pagers say "Page 1" without a total (`components.Pager(…, 0, …)` in `topic.templ:63` and
   `activity.templ:161`), though both pages know their counts (`topic`, `activity`; Claude). Commit history stays
   open-ended on purpose: counting a git walk is expensive.
4. A board card's description is cut to one line (`line-clamp-1`, `project_detail.templ:346`) (`project-detail`;
   Codex).
5. The repository commit list has no copy-SHA button; the pull request commit list does (`pr_commits.templ:74`)
   (`repo-commits`; Claude).
6. A dependency with no version shows an empty cell (`rubocop` in `repo-dependencies`; Claude).

Shot names refer to the wave 6 capture (spec.md, Comments, 2026-12-14).

## Scope

- Open milestones sort by due date (no due date last), and progress shows once.
- Headings inside release bodies are capped below the release title.
- Topic and activity pass their totals to the pager.
- Board card descriptions show up to three lines.
- Repository commit rows get the same copy-SHA button as pull request commits.
- An empty dependency version shows "—" with an accessible "any version".

## Acceptance criteria

- [ ] Each item in Scope done
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 6 re-score): opened by ticket 22.
