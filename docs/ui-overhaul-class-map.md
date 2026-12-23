# Mockup → shadcn class translation map

Source of truth for porting a mockup to a page: translate mockup classes mechanically using this map. If a mockup uses a
class not in this map, **halt and update the map first** — do not invent ad-hoc replacements during a port.

The original May 2026 mockups were Tailwind v3 play-CDN pages with their own token classes. They now live in
[`mockups/`](../mockups/README.md), already ported to the classes below and to Tailwind v4, so the map only matters when
translating an older mock or snippet.

## Token reference (CSS variables)

| Mockup variable   | shadcn variable in `tailwind/input.css` | Tailwind utility                                                                                       |
| ----------------- | --------------------------------------- | ------------------------------------------------------------------------------------------------------ |
| `--bg`            | `--background`                          | `bg-background`                                                                                        |
| `--surface`       | `--card`                                | `bg-card`                                                                                              |
| `--elevated`      | `--accent`                              | `bg-accent`                                                                                            |
| `--border`        | `--border`                              | `border-border`                                                                                        |
| `--border-strong` | `--border-strong`                       | `border-border-strong`                                                                                 |
| `--fg`            | `--foreground`                          | `text-foreground`                                                                                      |
| `--fg-2`          | `--muted-foreground`                    | `text-muted-foreground`                                                                                |
| `--fg-3`          | `--muted-foreground`                    | `text-muted-foreground`                                                                                |
| `--focus`         | `--ring`                                | `focus-visible:outline-ring`                                                                           |
| `--link`          | `--primary`                             | `text-primary`                                                                                         |
| `--success`       | `--success`                             | `text-success`, `bg-success`                                                                           |
| `--warn`          | `--warning`                             | `text-warning`                                                                                         |
| `--danger`        | `--destructive`                         | `text-destructive`                                                                                     |
| (solid button)    | `--success-fill`, `--destructive-fill`  | `bg-success-fill text-success-fill-foreground`, `bg-destructive-fill text-destructive-fill-foreground` |
| (diff row)        | `--diff-add`, `--diff-del`              | `bg-diff-add`, `bg-diff-del`                                                                           |
| (field border)    | `--input`                               | `border-input`                                                                                         |
| (card edge)       | `--card-edge`                           | none: `border-border` picks it on an outermost `bg-card`                                               |
| (field edge)      | `--field-edge`                          | none: `border-input` picks it on a field or `bg-field`                                                 |
| (field surface)   | `--field`                               | `bg-field`                                                                                             |

A button's variant says what it does, as on [`mockups/buttons.html`](../mockups/buttons.html). Markup that can't use
`components.Button` copies the variant's classes:

| Variant                    | Job                                                            | Look                                                                   |
| -------------------------- | -------------------------------------------------------------- | ---------------------------------------------------------------------- |
| `ButtonDefault`            | the one main action of a page header, toolbar, card or dialog  | `bg-primary text-primary-foreground`                                   |
| `ButtonOutline`            | everything else, Cancel in a dialog included                   | `border border-input bg-card hover:bg-accent`                          |
| `ButtonGhost`              | small tools, and Cancel at the end of a page form              | `text-muted-foreground hover:bg-accent hover:text-foreground`          |
| `ButtonDestructiveOutline` | asks before doing damage, or does damage that can be undone    | `border border-destructive/40 bg-card text-destructive`                |
| `ButtonDestructive`        | does the damage, inside the dialog the red outline opened      | `bg-destructive-fill text-destructive-fill-foreground`                 |
| `ButtonDestructiveGhost`   | a red icon in a row of small tools                             | `text-muted-foreground hover:bg-destructive/10 hover:text-destructive` |
| `ButtonSuccess`            | merges a pull request or turns auto-merge on, and nothing else | `bg-success-fill text-success-fill-foreground`                         |

A setting that stays on is `border border-input bg-card text-muted-foreground` when off and
`border border-foreground/60 bg-accent text-foreground` when on, with `aria-pressed`.

Utilities reach these variables through the `@theme inline` block in `tailwind/input.css`; a new token needs a
`--color-*` entry there too. Solid buttons use the `*-fill` pair, not `bg-success`/`bg-destructive`: those are tuned as
text on dark surfaces and turn neon or salmon as a fill. Form fields use `bg-field` (white in light, a 4% white lift in
dark, so a field reads the same on any surface) and `border-input`, which reaches 3:1 there and stays lighter on an
outlined button. Grey text is `text-muted-foreground` at full strength: `/60` and `/70` fall under 4.5:1.

## Utility classes

| Mockup class           | shadcn replacement                  | Notes                                                                                                                                                      |
| ---------------------- | ----------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `mono`                 | `font-mono`                         |                                                                                                                                                            |
| `fg2`                  | `text-muted-foreground`             |                                                                                                                                                            |
| `fg3`                  | `text-muted-foreground`             |                                                                                                                                                            |
| `b` (border container) | `border-border`                     | combine with `border` Tailwind utility                                                                                                                     |
| `bs` (stronger border) | `border-border-strong`              | requires the `--border-strong` token                                                                                                                       |
| `surface`              | `bg-card`                           |                                                                                                                                                            |
| `elevated`             | `bg-accent`                         | a selected row in the command palette also gets `shadow-[inset_3px_0_0_var(--color-primary)]`: the fill alone is too faint                                 |
| `hover-row`            | `hover:bg-accent`                   | table rows and list items: the fill alone, no left bar or padding shift. A left bar means selected                                                         |
| `link`                 | `text-primary`                      |                                                                                                                                                            |
| `tab-active`           | `text-foreground border-foreground` | apply to active tab anchor                                                                                                                                 |
| `prose`                | `prose`                             | Long-form Markdown (README, PR description). From `@tailwindcss/typography`, loaded with `@plugin` in `tailwind/input.css`; pair with `dark:prose-invert`. |

A `prose` body that holds user Markdown on a page with its own section headings (the release page) caps its headings
with `[&_h1]:text-[17px] [&_h2]:text-[15px] [&_h3]:text-sm`, so a body `#` never outranks the page's `h2`s.

### Creation-form footer

A creation form ends with `components.RequiredNote` (`<p class="text-[12px] text-muted-foreground">` with a red `*`)
above `<div class="flex items-center gap-3 pt-2 border-t border-border">`: the primary button first, any secondary
(`ButtonOutline`, e.g. Save draft) next, then a `ButtonGhost` Cancel, left-aligned. Settings forms keep a right-aligned
Save. Copy the markup from `repo_new.templ`; the mocks in `mockups/` use the same classes.

## Tailwind v4 names

The build runs Tailwind v4, which moved several scales down a step. Mockups and shadcn snippets written for v3 still use
the old names; translate them:

| v3 name                                               | v4 name                                                                |
| ----------------------------------------------------- | ---------------------------------------------------------------------- |
| `shadow-sm`                                           | `shadow-xs`                                                            |
| `shadow`                                              | `shadow-sm`                                                            |
| `rounded-sm`                                          | `rounded-xs`                                                           |
| `rounded`                                             | `rounded-sm`                                                           |
| `blur-sm`, `backdrop-blur-sm`                         | `blur-xs`, `backdrop-blur-xs`                                          |
| `outline-none`                                        | `outline-hidden` (v4's `outline-none` only sets `outline-style: none`) |
| `ring`                                                | `ring-3` (a bare `ring` is 1px in v4)                                  |
| `flex-shrink-0`, `flex-grow`                          | `shrink-0`, `grow`                                                     |
| `bg-opacity-50` and the other `*-opacity-*` utilities | an opacity modifier on the color, e.g. `bg-black/50`                   |

`rounded-xs`, `rounded-md` and `rounded-lg` follow `--radius`; `rounded-sm` is a fixed 0.25rem.

`space-y-*` and `divide-y` put their margin or border on every child except the last. A last child that renders nothing
(a hidden input, `<script>`, a closed `<dialog>`, a panel hidden with `x-show`) therefore leaves a gap or a stray border
under the last visible row: put such elements first or outside the container. When rows toggle with `x-show`, use
`flex flex-col gap-*`, which skips hidden rows. A child's own `mt-*`/`mb-*` now applies alongside `space-y-*` instead of
being overridden by it.

## Component-replaced classes

These mockup classes correspond to components in `internal/view/components/`. Use the component, do not copy the class.

| Mockup classes                                                                            | Replace with component                              |
| ----------------------------------------------------------------------------------------- | --------------------------------------------------- |
| `dropdown-wrap`, `dropdown-panel`, `dropdown-item`, `dropdown-divider`, `dropdown-header` | `components.DropdownMenu*`                          |
| `avatar`                                                                                  | `components.Avatar`                                 |
| `badge`, `badge--open`, `badge--closed`, `badge--merged`, `badge--draft`                  | `components.Badge` (variant prop carries the state) |
| `skip-link` (link element only)                                                           | already in layout; styled in `tailwind/input.css`   |

## Badge colours

A badge's colour means the same thing on every page, as on [`mockups/badges.html`](../mockups/badges.html).
`components.Badge` is 22px, for rows and titles; `components.SmallBadge` is 18px, for tabs and comment headers. A badge
that needs attributes of its own (a link, `x-show`) puts `components.BadgeClass` or `SmallBadgeClass` on its element.

| Variant            | Colour               | Meaning                                                                            |
| ------------------ | -------------------- | ---------------------------------------------------------------------------------- |
| `BadgeSuccess`     | green                | good, live or in effect: Open, Approved, Verified, Latest, Active                  |
| `BadgeDone`        | purple               | finished as planned: Merged, Closed · completed                                    |
| `BadgeDestructive` | red                  | failed or blocking: Changes requested, Revoked, P0, a pull request closed unmerged |
| `BadgeWarning`     | amber                | worth a look: Pending, Unverified, Pre-release, P1                                 |
| `BadgeChanged`     | solid blue           | changed since you looked, and nothing else                                         |
| `BadgeNew`         | solid black or white | new to you, and nothing else                                                       |
| `BadgeNeutral`     | grey                 | ended, paused or waiting: Draft, Archived, Locked, Outdated, P2                    |
| `BadgeOutline`     | outline              | a fact, never a state: Public, Private, Owner, a type, a rule, P3                  |

`VisibilityBadge`, `IssueStateBadge` and `PriorityBadge` pick the variant themselves. Icons and words in the purple use
`components.DoneTextClass`. Repository labels keep the colour their owner picked.

## Promoted utility classes (no shadcn equivalent)

These classes are defined with `@utility` in `tailwind/input.css`, so variants work on them. They are used **by their
original names** in templ files.

- `grid-bg` — radial-masked grid background on home hero / auth pages
- `heatmap-cell-0`, `heatmap-cell-1`, `heatmap-cell-2`, `heatmap-cell-3`, `heatmap-cell-4` — commit heatmap intensity
  scale
- `dark-only`, `light-only` — plain classes the layout's theme script toggles with `hidden`; no CSS rule behind them

## Inline `<style>` blocks

**Inline `<style>` blocks in mockup HTML files do not survive the port.** Anything inside an inline `<style>` either:

1. Translates to Tailwind utilities (via this map), or
2. Gets promoted to `tailwind/input.css` (only `grid-bg` and the `heatmap-cell-*` scale qualify so far).

## Updating this map

When a port discovers a mockup class missing from this map:

1. Stop the port.
2. Decide which case it is:
   - Has a clean shadcn equivalent → add row to the utility classes table.
   - No shadcn equivalent but reusable → add to the promoted utilities section AND as an `@utility` in
     `tailwind/input.css`.
   - One-off → translate inline using a comment in the templ file (`<!-- mockup: .xyz -->`).
3. Commit the map update separately from the port commit, with subject
   `docs(ui): extend class translation map for <reason>`.
