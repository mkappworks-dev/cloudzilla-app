# Post forms without JavaScript: a server-rendered CSRF field

Created: 2026-12-18
Category: bug
Status: ready-for-agent

Spec: [../spec.md](../spec.md).

## Scope

- `internal/middleware/csrf.go`: store the request's token (read or newly generated) in the request context;
  export `CSRFToken(ctx) string`. Skipped paths need nothing.
- `components.CSRFField()`: `<input type="hidden" name="csrf_token" value={ middleware.CSRFToken(ctx) }/>`; renders
  nothing when the token is empty (tests render pages without the middleware).
- Every server-rendered `<form method="post">` (about 66 in 35 `.templ` files, plus any form component that renders
  `method="post"`) includes `@components.CSRFField()` as its first child, so `space-y-*`/`divide-y` keep styling the
  last real element. Find them with a case-insensitive grep for `method="post"` and `method={`.
- `layout.templ`'s `injectCSRF` is unchanged: it already skips a form with the field, and still covers forms built in
  the browser.
- A test that fails if a `.templ` file has a `method="post"` form without `CSRFField` (a scan in `internal/view`, like
  the existing template scanners), so new forms can't regress.
- Check `Cache-Control` on pages that render forms; none may be `public`.
- Docs: `docs/access-control.md` CSRF section and `docs/htmx-patterns.md` (the line about the field the layout adds).

## Acceptance criteria

- [ ] With JavaScript disabled, on a throwaway server: sign-in, a new issue, an issue comment, a discussion reply via
      `?reply_to=` (lands on `#reply-<id>`), a settings save, and logout all succeed; before the change they answered 403
- [ ] With JavaScript on, nothing changes: each form posts one `csrf_token` (no duplicate field), htmx forms unchanged
- [ ] First visit with no cookie: the rendered field equals the cookie set in the same response; test
- [ ] Middleware test for `CSRFToken`; component test for empty vs set; the scanner test passes and fails on a planted
      form
- [ ] Docs updated; `npm run fmt:check` passes
