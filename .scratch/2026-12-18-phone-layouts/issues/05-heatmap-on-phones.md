# Heatmap at natural size on phones

Created: 2026-12-18
Category: enhancement
Status: done

Spec: [../spec.md](../spec.md).

## Scope

- `internal/view/components/heatmap.templ` (both variants, profile and dashboard): below `sm`, the grid keeps fixed
  cells (about 10px plus gap) inside an `overflow-x-auto` strip that starts scrolled to the most recent week; the
  weekday labels stay fixed beside it; month labels no longer collide.
- `cmd/server/frontend/static/scroll-strip.js`: a `data-scroll-strip="end"` mode that starts a strip at its end (it
  already fades the edges that can scroll). The accessible table of non-zero days is unchanged.
- Mocks: `profile.html`, `home.html`.

## Acceptance criteria

- [x] At 390 heatmap cells are at least 9px wide and month labels do not overlap, on profile and dashboard
- [x] The strip starts at the latest week and shows a fade on the start edge
- [x] At 820 and 1440 the heatmap is unchanged (1440 pixel-identical before/after)
- [x] Mocks match, verified at 1440, 820 and 390, light and dark

## Comments

Claude, 2026-12-18: the phone strip applies to `HeatmapLarge` only above 26 weeks, so the repo sidebar's 13-week
heatmap keeps stretching to the card width on phones (390 pixel-identical before/after). `scroll-strip.js` now ignores
a strip whose `overflow-x` is `visible`, so the heatmap's strip, which scrolls only below `sm`, never fades on wider
screens.
