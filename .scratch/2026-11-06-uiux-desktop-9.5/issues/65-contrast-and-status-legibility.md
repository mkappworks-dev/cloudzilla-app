# Contrast on label chips, disabled buttons and small badges

Created: 2026-12-13
Category: enhancement
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-6` | `.worktrees/fix+uiux-polish-wave-6` | — | polish (wave 5 findings) | M | A11y +0.3, Dark +0.1 |

## Problem

Accessibility is still the lowest dimension (Claude 7.75, Codex 8.75). What the wave 5 shots show:

1. Pale label colours: the cyan "enhancement" dot in the label menu and its chip on white (light); the teal "help
   wanted" chip on a selected grey row (dark) (`pulls-filter-menu`, `issues-filter-menu`, `issues-bulk-select`).
2. Disabled primary buttons are plain grey with low-contrast text, and the reason sits in a paragraph away from the
   button (`pull-new-empty-compare`, `org-new`).
3. The slash-circle run status (skipped or cancelled) is unclear at a glance; ticket 61 gave the icons sr-only text, but
   sighted users get no label (`repo-checks`, `actions`, `repo-tree`).
4. Ruby and Python language badges on gists are thin purple on the dark list (`gists`).

Shot names refer to the wave 5 capture (spec.md, Comments, 2026-12-13).

## Scope

- `LabelChip` and the label menu dot keep 4.5:1 for text and 3:1 for the dot against both the row and its selected
  state, in both themes; ticket 61's contrast test covers the selected row.
- Disabled primary buttons meet 3:1 against their surface and carry the reason (`aria-describedby` and a tooltip).
- Cancelled and skipped statuses show a visible word on hover and in list rows where space allows.
- Language badges use the same weight as the neutral ones.

## Acceptance criteria

- [x] Each item in Scope done
- [ ] The axe gate stays green; any new allowlist entry has a reason
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Comments

2026-12-13 (wave 5 re-score): opened by ticket 22.

2026-12-13 (triage): ready-for-agent. Decisions, narrowing the scope:

- `LabelChip` computes its dark text against the page (`chipColors`, `label_chip.templ:70`), not a selected row's
  `bg-muted`. Check the dark chip against both and shift until both reach 4.5:1; extend `label_chip_test.go` to the
  selected surface.
- The menu's colour dot (`list_filter.templ:132`) sits beside the label's name, so it carries no meaning alone: give it
  a 1px ring (`ring-1 ring-black/15 dark:ring-white/20`) so pale colours stay visible. No 3:1 rule for it.
- Disabled buttons keep `disabled:opacity-50` (WCAG exempts inactive controls), but each disabled submit names its
  reason with `aria-describedby` and a `title`, starting with the new pull request form and new organization.
- Run status icons already carry `<title>` and `aria-label` (`run_status_icon.templ`). Add the visible word beside the
  icon for cancelled and skipped in the Actions run list and the checks list only; commit and tree rows keep the icon.
- Gist language chips come from Go strings (`gistLanguage`, `handler/render_helpers.go:48`); render them through
  `components.Badge` so they match the other badges in weight and size.

2026-12-13 (triage): all of 63–70 ship as one branch and one PR, `fix/uiux-polish-wave-6`, a commit per ticket in number order. `Blocked by` is that commit order.

2026-12-14 (implemented): Label menu dot ring, aria-describedby and title on the disabled submits (new pull request, new organization), a visible Cancelled/Skipped word (`RunStatusWord`, hidden from AT) in the Actions run list and the checks lists, and gist language chips through `components.Badge` shipped, with mocks. The dark `LabelChip` already reached 4.5:1 on the page, `bg-muted` and `bg-accent`, so only a test for the selected surface was added. The axe gate was not run locally, so its box stays unticked.
