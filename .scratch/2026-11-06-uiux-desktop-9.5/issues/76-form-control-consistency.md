# One select style, and invalid fields that look invalid

Created: 2026-12-14
Category: enhancement
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-7` | `.worktrees/fix+uiux-polish-wave-7` | — | polish (wave 6 findings) | M | Visual +0.2, A11y +0.1 |

## Problem

Form controls still render two ways (wave 6, Claude):

1. 33 `<select>` elements are hand-styled native selects (team members and repos, collaborators, org members,
   explore, Actions filters, repo default branch, pull request compare); 6 use `components.Select` with its chevron.
   They differ in arrow, height and radius (`org-team`, `repo-settings`, `pull-new`, `actions`).
2. A focused invalid field shows the blue focus ring over its red border, so the first error after submit reads as
   focused rather than invalid; dark mode gets a heavy double ring (`login-wrong-password`, `register-invalid`,
   `issue-new-error`).
3. Board columns, the Add column outline and list dividers are very faint on the dark canvas (`project-detail`,
   `issues`; Codex).

Shot names refer to the wave 6 capture (spec.md, Comments, 2026-12-14).

## Scope

- Every select goes through `components.Select` (or shares its classes where a wrapper won't fit).
- An invalid field keeps a red ring while focused.
- Dark board column and divider tokens raised so nested surfaces read, without touching text colours.

## Acceptance criteria

- [x] Each item in Scope done
- [x] The axe gate stays green
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 6 re-score): opened by ticket 22.

2026-12-14 (triage): ready-for-agent. Decisions:

- Selects: convert each native `<select>` to `components.Select`. Where a page wraps its own `relative` div and chevron
  (`actions.templ` `actionsSelect`/`chevronDown`/`dispatchChevron`), delete the local wrapper and chevron. Callers
  override size through the `class` attribute (twMerge drops the defaults), for example `"class": "h-8 text-[13px]"` for
  the filter bars and `font-mono` for the dispatch ref. `Select` gets `bg-field` to match `Input` (it is `bg-transparent`
  now). One component, one arrow (13px), one radius. A select inside a flex row that must stay `w-auto` gets the wrapper
  class through a new optional `wrapperClass` attr key, stripped before spreading; add only if a site needs it.
- Sites (all of `grep -rn "<select" internal/view`): `team_members`, `team_repos` (x3), `repo_collaborators`,
  `org_members`, `search`, `explore`, `actions` (x7), `repo_settings` (x2), `security_secrets`, `repo_import`, `pull_new`
  (x2), `package_detail`, `owner_packages` (x3), `user` (x2), `org_settings` (x3), `push_mirrors`. `repo_new.templ` is a
  custom popup, not a native select; leave it.
- Overlap: `repo_collaborators.templ`, `org_members.templ`, `org_settings.templ` and `repo_settings.templ` are also
  touched by `fix/confirm-identity-dialog`. Edit only the `<select>` blocks there, no reflow, and say so in the PR.
- Invalid fields: the focus ring is the base `:focus-visible` outline in `--ring` (`tailwind/input.css:229`) over
  `aria-invalid:border-destructive`. Add `[aria-invalid="true"]:focus-visible { outline-color: hsl(var(--destructive)) }`
  in the base layer (after the `input:focus-visible` rule), so the ring turns red and no second blue ring stacks. Fields
  with their own `focus:ring-2 focus:ring-ring` (`edit_file.templ`, `issue_new`) get `aria-invalid:focus:ring-destructive`.
  Check `login-wrong-password`, `register-invalid`, `issue-new-error` in both themes.
- Dark tokens: raise `.dark --border` from 10% to 14% white, and give board columns (`project_detail.templ:166`,
  `bg-muted/30`) `bg-muted/50` plus `border-border-strong` if `border-strong` is mapped in `@theme` (check); the Add column
  outline uses `border-border-strong` too. Text tokens untouched. Re-check contrast of nested surfaces with the axe gate.
- Tests: `Select` render test (chevron, `bg-field`, class override), a guard test that no `.templ` under `internal/view`
  outside `components/select.templ` contains `<select` (so the 33 can't drift back), axe gate.
- Mocks: every standing mock with a native select (`grep -l "<select" mockups/*.html`), `input.css` in `mockups/` if it
  copies the tokens, `login.html`/`register.html` for the invalid state.

2026-12-14 (triage): all of 71–78 ship as one branch and one PR, `fix/uiux-polish-wave-7`, a commit per ticket in number order. `Blocked by` is that commit order.

2026-12-14 (implemented): every native `<select>` under `internal/view` (33) now goes through `components.Select`: one 13px chevron, `bg-field`, one radius, with height and text size passed as class overrides and a new `wrapper` attribute for a select that mustn't fill its parent. `actions.templ`'s own wrapper, chevrons and `actionsSelect` are gone, and `repo_new`'s custom Alpine dropdown is left as it is. `internal/view/select_guard_test.go` fails if a hand-written `<select>` returns. A focused `aria-invalid` field keeps a red outline and ring (`tailwind/input.css`); dark `--border` is 14% and `--border-strong` 22%, and board columns and the Add column outline use `border-border-strong` with `bg-muted/50`. Text tokens untouched. The axe gate passes (166 tests, fresh seeded DB). All 47 selects in the standing mocks use the same markup, and `project_board.html` matches the columns. Overlap: the `<select>` blocks in `repo_collaborators`, `org_members`, `org_settings` and `repo_settings` are the only edits there, for `fix/confirm-identity-dialog`'s rebase. Checked on the real actions, pull request, board and register pages and on the mocks at 1440 in light and dark.
