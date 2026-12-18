# Post forms without JavaScript: a server-rendered CSRF field

Created: 2026-12-18
Category: bug
Status: done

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

- [x] With JavaScript disabled, on a throwaway server: sign-in, a new issue, an issue comment, a discussion reply via
      `?reply_to=` (lands on `#reply-<id>`), a settings save, and logout all succeed; before the change they answered 403
- [x] With JavaScript on, nothing changes: each form posts one `csrf_token` (no duplicate field), htmx forms unchanged
- [x] First visit with no cookie: the rendered field equals the cookie set in the same response; test
- [x] Middleware test for `CSRFToken`; component test for empty vs set; the scanner test passes and fails on a planted
      form
- [x] Docs updated; `npm run fmt:check` passes

## Comments

**Claude, 2026-12-18.** 65 `method="post"` forms in 35 `.templ` files start with `@components.CSRFField()`, and
`CommentEditor` renders it when its attributes say `method: post` (the discussion reply box). With JavaScript off on a
throwaway server, sign-in, a new issue, a discussion reply via `?reply_to=` (lands on `#reply-<id>`), the email privacy
save and logout answered 403 on origin/main and 303 now. Two caveats:

- The issue comment box is `hx-post` only, with no `method` or `action`, so without JavaScript it submits as a GET to
  the issue page, before and after. The spec puts such forms out of scope; posting it without JavaScript needs a plain
  form endpoint.
- Sign out sits in the avatar menu, which needs Alpine to open; the check submitted its form directly.

With JavaScript on, a census of 134 forms on 24 pages is identical before and after: each of the 41 POST forms holds
one `csrf_token`, as its first child, and no htmx-only form gained one. No page sends `Cache-Control: public`.
