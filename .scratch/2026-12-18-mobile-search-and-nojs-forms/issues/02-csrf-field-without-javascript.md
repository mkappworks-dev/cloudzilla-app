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
- The issue and pull request comment composer (`CommentEditor` on `issue_detail` and `pull_detail`) gets
  `method="post"` and an `action`; `CreateIssueComment` and `CreatePullComment` answer a plain form post (no
  `HX-Request`) with `303` to `#comment-<id>`, as #414 did for discussion replies. The htmx path is unchanged.
- Sign out works without JavaScript: the avatar menu needs Alpine to open, so the header renders a `<noscript>` Sign
  out form beside it (mirrored in `mockups/shell.js`); the page looks the same with JavaScript on.
- Check `Cache-Control` on pages that render forms; none may be `public`.
- Docs: `docs/access-control.md` CSRF section and `docs/htmx-patterns.md` (the line about the field the layout adds).

## Acceptance criteria

- [x] With JavaScript disabled, on a throwaway server: sign-in, a new issue, an issue comment, a discussion reply via
      `?reply_to=` (lands on `#reply-<id>`), a settings save, and logout all succeed; before the change they answered 403
- [x] With JavaScript disabled, an issue and a pull request comment post and land on `#comment-<id>` (303); before,
      the composer submitted as a GET and nothing was saved; router test for the 303, the anchor and the htmx path
- [x] With JavaScript disabled, Sign out is a visible header button at 390 and 1440 and signs out (303); before, it
      sat in a menu that cannot open; with JavaScript on the header is pixel-identical at 390, 768 and 1440 in both
      themes and the avatar menu still holds Sign out
- [x] With JavaScript on, nothing changes: each form posts one `csrf_token` (no duplicate field), htmx forms unchanged
- [x] First visit with no cookie: the rendered field equals the cookie set in the same response; test
- [x] Middleware test for `CSRFToken`; component test for empty vs set; the scanner test passes and fails on a planted
      form
- [x] Docs updated; `npm run fmt:check` passes

## Comments

**Claude, 2026-12-18.** 65 `method="post"` forms in 35 `.templ` files start with `@components.CSRFField()`, and
`CommentEditor` renders it when its attributes say `method: post` (the discussion reply box). With JavaScript off on a
throwaway server, sign-in, a new issue, a discussion reply via `?reply_to=` (lands on `#reply-<id>`), the email privacy
save and logout answered 403 on origin/main and 303 now (logout submitted directly; see the comment below).

With JavaScript on, a census of 134 forms on 24 pages is identical before and after: each of the 41 POST forms holds
one `csrf_token`, as its first child, and no htmx-only form gained one. No page sends `Cache-Control: public`.

**Claude, 2026-12-18.** The comment composer now posts without JavaScript: the issue and pull request forms carry
`method="post"` and `action`, the handlers answer a plain form post with `303` to the new `#comment-<id>` (issue entries
and `fragments.Comment` now carry that id), and with JavaScript on htmx still posts to the same endpoint and swaps the
fragment in; the form now also sends one `csrf_token` field beside the header. Left as they are: the composer's Close
issue button opens a dialog by script and Reopen is an `hx-patch` button, so neither works without JavaScript; the gist
comment form is also still htmx-only.

**Claude, 2026-12-18.** Sign out without JavaScript: a `<noscript>` icon button (the menu's log-out icon, `aria-label`
"Sign out") follows the avatar in the header and posts to `/api/auth/logout` with the CSRF field. It fits at 390px with
no overflow. With JavaScript on the `<noscript>` content is inert, so the header screenshots match origin/main byte for
byte at 390, 768 and 1440 in both themes.
