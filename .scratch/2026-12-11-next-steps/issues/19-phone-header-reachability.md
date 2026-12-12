# 19: Reach search, create and Explore from the header on phones

Created: 2026-12-11
Category: enhancement
Status: done

Spec: [spec.md](../spec.md) (Stream 4: phones, touch and editors)

Type: gap · Effort: S · Evidence: verified in code; look at 390px unverified

## Evidence

- The only search entry is `hidden md:flex` (`internal/view/layout/palette.templ:11`)
- The `+` menu is `hidden sm:block` (`layout/layout.templ:160`); Explore is `hidden lg:inline-flex` (`:153`)
- No `md:hidden` fallback anywhere in `internal/view/layout/`; ticket 52 checked overflow, not reachability

## User impact

Below 768px a user cannot search, jump or create anything from the header, and a phone has no Cmd-K or `/`.

## What to build

- [x] An icon-only search button below `md` opens the palette
- [x] Create and Explore reachable below their breakpoints (for example in the avatar menu)
- [x] Checked at 390 and 820 in light and dark; `mockups/shell.js` updated

## Comments

2026-12-11 (Claude): confirmed at 390 (no search, create or Explore in the header). Below `md` an icon button opens the
palette; the avatar menu carries Explore below `lg` and the `+` menu's items below `sm`. Checked at 360, 390, 820 and
1440 in light and dark, no overflow.
