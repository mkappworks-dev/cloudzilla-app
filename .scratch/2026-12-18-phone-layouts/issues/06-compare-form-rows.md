# Compare form in two rows at tablet width

Created: 2026-12-18
Category: enhancement
Status: done

Spec: [../spec.md](../spec.md).

## Scope

- `internal/view/pages/compare.templ`: below `lg`, the base pair (repository, branch) and the head pair (repository,
  branch) each take a two-column row, the arrow and Swap sit between or after them; from `lg` the wrappers are
  `lg:contents` so the single row is as today. The read-only base repository truncates (`truncate`, `min-w-0`) with
  the full name in `title`.
- Mock: `compare.html`.

## Acceptance criteria

- [x] At 820 and 390 no compare field wraps its text or overflows, and the base repository shows whole or truncated
      with a `title`
- [x] At 1440 the compare page is pixel-identical before/after
- [x] Mock matches, verified at 1440, 820 and 390, light and dark

## Comments

Claude, 2026-12-18: below `lg` the arrow is hidden (the rows' labels carry the direction) and Swap takes its own line
under the head row. The seed has no forks, so the cross-fork case was not captured; the head repository select
truncates like the base field. `pull_new.templ` has its own branch selects (`pullNewBranchSelect`), not this form, so
it is unchanged.
