# Views

## CSS

Tailwind v4 utilities only. `tailwind/input.css` is the whole config: `@theme` maps the tokens to utilities, and
`@source` scans only `internal/view/**/*.templ`, so a class that appears only in Go code isn't generated. Templates
outside `internal/view/` need their own `@source`.

`space-y-*` and `divide-y` style every child but the last: keep a rendered element last (hidden inputs, `<script>` and
`<dialog>` go first or outside), and use `flex flex-col gap-*` when rows toggle with `x-show`.

## Static assets

`cmd/server/frontend/` is embedded and served by `internal/assets`. Templates reference a file as
`assets.URL("/static/x.js")`, never as a literal path: the `?v=<content hash>` query is what lets browsers cache it for
a year. In dev they are read from disk per request; see [dev-loop](../../docs/dev-loop.md).
