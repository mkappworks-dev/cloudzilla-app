# Metadata before the composer below lg

Created: 2026-12-18
Category: enhancement
Status: done

Spec: [../spec.md](../spec.md).

## Scope

- `internal/view/pages/issue_new.templ`, `pull_new.templ`: the `<aside>` gets `order-first lg:order-none` (or the grid
  equivalent) so below `lg` it renders above the Compose card; compact spacing below `lg` (`pt-3` dividers, `gap-4`),
  two columns from `sm` to `lg`.
- `issue_detail.templ`, `pull_detail.templ`: the same on the detail grid, so below `lg` the metadata sits between the
  page header and the description. Reviewers, assignees, labels, milestone and linked items stay in the block;
  participants, notifications and the draft toggle may stay below via the same order rules if the block gets too tall
  (keep them in DOM order).
- Sidebar popovers (`absolute right-0 w-56`) stay inside the viewport at 390 and 820.
- Mocks: `issue_new.html`, `issue_detail.html`, `pull_new.html`, `pr.html`.

## Acceptance criteria

- [x] At 390 and 820 the sidebar's first section is above the composer (new forms) and above the description (detail
      pages), on real pages and mocks
- [x] At 1440 the four pages are pixel-identical before and after, light and dark
- [x] Assignee and label popovers open inside the viewport at 390
- [x] No timeline or composer markup moved (diff touches the `<aside>` and grid classes only)
- [x] Verified at 1440, 820 and 390, light and dark

## Comments

Claude, 2026-12-18: on the two detail pages the `<aside>` is `max-lg:contents`, so its sections join the page grid
below `lg`: notifications and maintainer (issue) and participants, notifications and the draft toggle (pull request)
take `max-lg:order-2` and sit after the main column, which takes `max-lg:col-span-full max-lg:order-1 max-lg:my-3`.
Those are the only classes outside the `<aside>`; no element moved. The new forms keep one `<aside>` block with
`max-lg:order-first`.
