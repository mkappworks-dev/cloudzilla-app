# 21: Keep unsent comment, issue and PR text across reloads

Created: 2026-12-11
Category: enhancement
Status: done

Spec: [spec.md](../spec.md) (Stream 4: phones, touch and editors)

Type: QoL · Effort: M · Evidence: verified in code

## Evidence

- No `localStorage`/`sessionStorage` draft writes or `beforeunload` in `internal/view` or `cmd/server/frontend/static`
- 14 `location.reload()` calls on issue and PR detail and the merge box (for example `issue_detail.templ:100,197`, `pull_detail.templ:141,197,201,334`, `mergeability_box.templ:177,192,217`)

## User impact

Reopening, requesting a review or updating a branch while a comment is half-written throws the text away.

## What to build

- [x] One draft helper on `MarkdownEditor`, keyed by URL and field, cleared on successful submit
- [x] A `beforeunload` guard on dirty editors
- [x] Works for new issue, new PR, comment, review summary and line comment

## Comments

2026-12-11 (Claude): `static/markdown-drafts.js` saves every `MarkdownEditor` textarea to `localStorage` under the
viewer's user id, page path and textarea id (sign-out drops them all, so a shared browser never shows another account's
draft) (300ms after typing), restores it with a "Restored your unsent draft. Discard it" note, and clears it when
its htmx form succeeds (a `HX-Retarget` form error keeps it) or, for a plain form, on the next page if that page is a
different one. A draft for an edit form is restored only while the server text is still the one it started from, and
drafts older than 14 days are pruned. Line-comment, reply and edit drafts reopen their collapsed form. Deliberate: the
`beforeunload` prompt fires only for an editor whose draft couldn't be stored. The issue and PR pages reload after many
actions, so prompting on every reload would interrupt work whose text is already safe.
