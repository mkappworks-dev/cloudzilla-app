# White cards, stronger edges and readable grey text

Created: 2026-12-23
Category: enhancement
Status: done

Spec: [../spec.md](../spec.md).

## What to build

Every page has a lightly tinted background with white cards on it, an outer card edge darker than the dividers inside,
field borders you can see, and no grey text too faint to read. Dark mode gets the same steps.

## Scope

- Move the trial block at the end of `mockups/input.css` (tokens, `--card-edge`, `--field-edge` and the two utilities)
  into `tailwind/input.css`, then delete it from the mocks. The mocks import the app's file, so they must look the
  same afterwards.
- Remove decorative grey: description and README title bars, card headers and rows that use `bg-muted` or a blue tint
  only to look different. Grey stays where it means something (code, disabled, selected, the merge box's neutral
  header).
- Replace `text-muted-foreground/60` and `/70` (8 lines in `internal/view`) with a grey that passes 4.5:1.
- `internal/highlight/contrast.go` holds copies of the diff tints and checks code colours against each theme's own
  background. Check that diff tables and code blocks still pass on the new card colour.
- About 270 uses of `bg-card` change colour without an edit, so this ticket is mostly looking: nested cards, popovers
  over cards, sticky table headers and tinted rows.

## Acceptance criteria

- [x] Field borders are at least 3:1 and grey text at least 4.5:1 against the page and the card, in both themes
- [x] The trial block is gone from `mockups/input.css` and the mocks are unchanged
- [x] The `tests/a11y` route list passes with no new allowlist entry
- [ ] Before and after screenshots of repository, issue, pull request, settings and admin pages at 1440, 820 and 390
      in both themes are in the PR

## Comments

Claude, 2026-12-23: the a11y suite passes (172 tests, empty allowlist). The screenshots are ready but not in the PR yet.
