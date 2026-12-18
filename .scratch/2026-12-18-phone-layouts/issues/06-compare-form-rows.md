# Compare form in two rows at tablet width

Created: 2026-12-18
Category: enhancement
Status: ready-for-agent

Spec: [../spec.md](../spec.md).

## Scope

- `internal/view/pages/compare.templ`: below `lg`, the base pair (repository, branch) and the head pair (repository,
  branch) each take a two-column row, the arrow and Swap sit between or after them; from `lg` the wrappers are
  `lg:contents` so the single row is as today. The read-only base repository truncates (`truncate`, `min-w-0`) with
  the full name in `title`.
- Mock: `compare.html`.

## Acceptance criteria

- [ ] At 820 and 390 no compare field wraps its text or overflows, and the base repository shows whole or truncated
      with a `title`
- [ ] At 1440 the compare page is pixel-identical before/after
- [ ] Mock matches, verified at 1440, 820 and 390, light and dark
