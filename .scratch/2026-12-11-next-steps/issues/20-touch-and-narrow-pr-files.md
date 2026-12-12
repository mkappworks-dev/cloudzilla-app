# 20: Touch targets and the PR Files tab at tablet and phone widths

Created: 2026-12-11
Category: enhancement
Status: done

Spec: [spec.md](../spec.md) (Stream 4: phones, touch and editors)

Type: QoL · Effort: S-M · Evidence: unverified: needs a touch device and 390/820 screenshots

## Evidence

- The add-line-comment button is `opacity-0 group-hover:opacity-100` and `h-4 w-4` (`pr_files.templ:457`); notification Done/Unsubscribe and project card delete are hover-revealed too (`notifications.templ:314`, `project_detail.templ:405`)
- No `hover: none` or `pointer: coarse` rule anywhere
- `#diff-root` stacks the file list above the diffs below `lg` with `max-h-[80vh]` (`pr_files.templ:111-112`); split view selectable at any width; diff cells are `whitespace-pre`

## User impact

On touch devices people can't see that a line can be commented on, and reviewing on a tablet means scrolling past the file list and side-scrolling every line.

## What to build

- [x] Hover-revealed controls visible under `@media (hover: none)`, hit areas at least 24px
- [x] File list collapses into a disclosure below `lg`; unified forced below `md`; soft-wrap toggle
- [x] Screenshots at 390 and 820 in light and dark as evidence

## Comments

2026-12-11 (Claude): confirmed on a touch context at 390 and 820: the line-comment `+` was `opacity: 0` and Tailwind's
`group-hover` never fires without a hover. A `touch` variant (`@media (hover: none)`) now shows it, the notification row
actions and the project card delete. The `+` keeps its 24px hit area from `before:-inset-1`, and the line-number column
gets `min-w-14` so it no longer covers the number. Below `lg` the file list is a disclosure that folds again after a
jump; below `md` the diff is unified and the layout toggle hidden; "Wrap lines" persists per browser. On phones the
notification row shows its actions in place of the time, which would otherwise squeeze the title to two letters.
