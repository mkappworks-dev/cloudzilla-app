# UI conventions

What the shared classes and components mean. The tokens themselves are in `tailwind/input.css`, and the standing mocks
in [`mockups/`](../mockups/README.md) use the same ones.

## Buttons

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
| `ButtonLink`               | an action that reads as text                                   | `text-foreground underline-offset-4 hover:underline`                   |
| `ButtonSuccess`            | merges a pull request or turns auto-merge on, and nothing else | `bg-success-fill text-success-fill-foreground`                         |

A setting that stays on is `border border-input bg-card text-muted-foreground` when off and
`border border-foreground/60 bg-accent text-foreground` when on, with `aria-pressed`.

Utilities reach these variables through the `@theme inline` block in `tailwind/input.css`; a new token needs a
`--color-*` entry there too. Solid buttons use the `*-fill` pair, not `bg-success`/`bg-destructive`: those are tuned as
text on dark surfaces and turn neon or salmon as a fill. Form fields use `bg-field` and `border-input`. `bg-field` is
white in light and a 4% white lift in dark, so a field looks the same on any surface. `border-input` reaches 3:1 there
and stays lighter on an outlined button. Grey text is `text-muted-foreground` at full strength: `/60` and `/70` fall
under 4.5:1.

## Prose

A page with its own section headings (the release page) can hold user Markdown in a `prose` body. That body caps its
headings with `[&_h1]:text-[17px] [&_h2]:text-[15px] [&_h3]:text-sm`, so a body `#` is never larger than the page's
`h2`s.

## Creation-form footer

A creation form ends with `components.RequiredNote` (`<p class="text-[12px] text-muted-foreground">` with a red `*`)
above `<div class="flex items-center gap-3 pt-2 border-t border-border">`. That holds the primary button first, any
secondary (`ButtonOutline`, e.g. Save draft) next, then a `ButtonGhost` Cancel, left-aligned. Settings forms keep a
right-aligned Save. Copy the markup from `repo_new.templ`; the mocks in `mockups/` use the same classes.

## Tailwind v4 names

The build runs Tailwind v4, which moved several scales down a step. Snippets written for v3 still use the old names;
translate them:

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
under the last visible row. Put such elements first or outside the container. When rows toggle with `x-show`, use
`flex flex-col gap-*`, which skips hidden rows. A child's own `mt-*`/`mb-*` now applies alongside `space-y-*` instead of
being overridden by it.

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

## Settings sections

`internal/view/sections.go` lists every section of the repository, organization, account and admin settings, and the
admin tabs. The settings menus and the ⌘K palette both read it, so add a new section there.

- `Path` is the section's `#anchor`, which must exist on the page.
- `Also` holds other words people type for it, such as "2FA" for two-factor authentication.
- `Inside` marks a card within another section. The palette lists it and the menu doesn't.
- The palette's list is in the HTML of every page. Leave out what the viewer can't open, and add no query for it.

## Custom utilities

Defined with `@utility` in `tailwind/input.css`, so variants work on them:

- `grid-bg`: the radial-masked grid behind the home hero and the auth pages
- `heatmap-cell-0` to `heatmap-cell-4`: the commit heatmap's intensity scale

`dark-only` and `light-only` are plain classes the layout's theme script toggles with `hidden`; no CSS rule is behind
them.
