# HTMX Patterns & Template Parsing

## HTMX Pattern (Example: Close Issue)

Fragment (`internal/view/fragments/issue_detail.templ`):

```templ
templ IssueDetail(data view.IssueDetailFragData) {
	<div id="issue-detail" ...>
		if data.Issue.State == "open" {
			<button
				hx-patch={ "/api/v1/repos/" + data.Owner + "/" + data.Repo + "/issues/" + strconv.Itoa(data.Issue.Number) }
				hx-vals={ `{"state":"closed"}` }
				hx-target="#issue-detail"
				hx-swap="outerHTML"
			>
				Close issue
			</button>
		}
	</div>
}
```

Handler:

```go
func (h *Handler) UpdateIssue(w http.ResponseWriter, r *http.Request) {
    // ... fetch and update issue ...
    if r.Header.Get("HX-Request") == "true" {
        h.render(w, r, fragments.IssueDetail(view.IssueDetailFragData{...}))
        return
    }
    writeJSON(w, http.StatusOK, issue)
}
```

HTMX flow: button click → PATCH → handler renders the fragment → HTMX replaces `#issue-detail` outerHTML

## Request Parameters

- **POST, PUT and PATCH** send a body: the element's form (`elt.form`, or the closest `<form>`), the submitter's name
  and value, `hx-include` and `hx-vals`. A button inside a form therefore posts the form's fields too. To send none,
  empty the body in `hx-on::config:request`, as the "Email me a code" button in `confirm_fields.templ` does (htmx 4
  dropped `hx-params`).
- **GET and DELETE** send their parameters in the query string, and include a form only when the requesting element is
  the form itself. Go's `r.ParseForm` ignores DELETE bodies anyway, so handlers read them with `r.URL.Query()` or
  `r.FormValue`.

Keep `hx-delete` off forms that hold secrets: a password field, or the `csrf_token` input every form whose `method`
isn't GET carries (`@components.CSRFField()` server-side, or the layout's `injectCSRF` for forms built in the browser),
would end up in the URL, which reverse proxies record in their access logs. The CSRF token already travels in the
`X-CSRF-Token` header.

fetch sends a form body as `application/x-www-form-urlencoded;charset=UTF-8`, so handlers test the media type with
`isFormEncoded(r)`, not with string equality.

## Attribute Inheritance

htmx 4 doesn't inherit attributes by default. `hx-target`, `hx-swap`, `hx-confirm`, `hx-headers` and the rest apply only
to the element that carries them, unless the ancestor writes them with the `:inherited` suffix. The layout sets
`hx-headers:inherited` on `<body>` to send `X-CSRF-Token` with every request. An element with its own `hx-headers`
replaces that value and gets a 403 on its first non-GET request.

## Error Responses

htmx 4 swaps 4xx and 5xx responses by default. `htmxConfig` in `layout.templ` turns that off
(`noSwap: [204, 304, "4xx", "5xx"]`), because handlers answer errors with JSON (`writeError`) and the layout's
`htmx:response:error` listener shows its `error` field as a toast. It also sets `defaultTimeout: 0`: htmx 4 aborts
requests after 60 seconds by default, and a merge can take longer.

A form in a modal dialog shows its error inline instead, where a toast would sit behind the backdrop, and so does a
validation error on a page form, next to the fields (the repo settings General form). `renderFormError` answers 200 with
`HX-Retarget` pointing at the form's error slot, so the form tells success from error by `ctx.hx.retarget`.

The shared confirmation (`components.ConfirmDialog`) shows `hx-confirm` as plain text. For links or a list, put a
`<template data-confirm-details>` inside the trigger; the dialog copies it under the message, as the branch delete does
for the pull requests it affects.

A dialog form marked `data-confirm-identity` keeps its error slot for the confirmation: the identity dialog moves
anything retargeted there under its own password field. `renderFormRefusal` marks a refusal that isn't about the
confirmation with `data-form-refusal`: the identity dialog closes and leaves the message in the form's own slot. It also
takes the real status, which the [admin mode](./access-control.md#admin-mode) audit entry records instead of the 200. A
form can instead answer a refusal of its own fields by rendering itself again with the error on the field, 200 into its
`hx-target`, which closes the identity dialog. The Users page's Invite and New user dialogs (`AdminInviteForm`,
`AdminNewUserForm`) work this way.

A settings form that saves with `hx-post` answers through helpers in `internal/handler` that keep the old response for a
non-HTMX request: `settingsError` answers HTMX with JSON, `redirectAfterSave` with `HX-Redirect` and a 204, and
`refuseSettingsForm` puts a `SettingsErrorMessage` code in the form's error slot (or redirects to
`/settings?profile_error=…`). A one-time secret the next page shows, such as a new token or backup codes, still reaches
it: the flash cookie rides on the `HX-Redirect` response.

## hx-on Attributes

htmx 4 event names use colons: `htmx:after:request`, `htmx:after:swap`, `htmx:response:error`. Bind them as
`hx-on::after:request`, short for `hx-on:htmx:after:request`. htmx 4 ignores the 2.x spellings `hx-on--after-request`
and `hx-on::after-request`, and with one colon, `hx-on:after:request` listens for a DOM event called `after:request`,
which htmx never fires.

The handler runs with the event's `detail` in scope, which for htmx events is `{ctx}`:

- Test success with `ctx.response.status<400`; 2.x's `event.detail.successful` is gone.
- Read response headers from `ctx.hx`, lowercased without dashes: `HX-Retarget` is `ctx.hx.retarget`. Once htmx applies
  it, `ctx.target` holds that selector string, not an element.
- Events bubble, so a form's handler also runs for requests from elements inside it, such as the Markdown preview button
  or "Email me a code". Guard it with `event.target===this`.

templ compiles an attribute that starts with `hx-on:` and has an `{ expr }` value as a script attribute. Pass a computed
handler through `templ.Attributes{…}...` instead, as `repo_transfers.templ` does.

## Toasts

- **From the handler:** call `toast(w, type, message)` before writing the body. It sets `HX-Trigger: {"toast": …}`, and
  `ToastContainer` shows it. `toastWithLink` adds a link and keeps the toast up for 8 seconds.
- **`data-toast` on the requesting element:** shown when the request succeeds. `htmx:after:request` fires before the
  swap, so this works even when the response swaps the element out. Don't also send a handler toast for that request, or
  both show. The listener skips a 4xx, a 5xx and any response carrying `HX-Retarget`: `renderFormError`'s form errors
  come back as 200s, so send that header only with form errors, or for a request without `data-toast` whose handler
  sends the toast (deleting a pull request's last comment). When the response carries `HX-Redirect` or `HX-Refresh`, the
  listener stashes the toast for the next page instead.
- **Across a reload or redirect:** stash the toast in `sessionStorage` under `cz-toast`, and the next page shows it. An
  `hx-on::after:request` handler that stashes one should look for `ctx.hx.redirect` or `ctx.hx.refresh` rather than
  trust the status alone, because form errors come back as 200 swaps. It should also check `event.target===this`, which
  skips requests that bubble up from controls inside the element, like the "Email me a code" button in the identity
  dialog. `stashToast` in `internal/view/pages/repo_transfers.templ` does both. A plain
  `<form method="POST" data-toast="…">` is stashed on submit, before the server answers, so a failed save still shows it
  on the next page: give a form whose handler can fail `hx-post` instead.

## Copy Controls

Every copy control calls `czCopy(text, source)` from `static/copy.js` and confirms only when it resolves to true.
`components.CopyButton`, `CopyText` and `CommandCard` do this for you; `TestCopyControlsGoThroughCzCopy` fails a
template that writes to the clipboard itself. When the browser refuses, `czCopy` tries the older `execCommand` (plain
HTTP has no `navigator.clipboard`), then selects `source` and shows an error toast, "Copy failed. Text selected, copy it
by hand." With no `source`, as for a full commit hash, the toast holds the text, selected, until dismissed. A dialog's
button says "Copy failed" itself, because a toast sits behind the backdrop. `CommandCard` confirms on its own label, and
the others with a tick and a success toast named after the control's label.

## Bulk Selection on Lists

The repo issue and pull request lists tick rows for bulk actions, for a viewer with write access (`CanWrite`, the same
check the single-item routes make). `BulkSelectHead` draws the select-all box beside the column headings and, once rows
are ticked, the action bar; `BulkRowCheckbox` is the per-row box, set on a row by `SelectID`. The
`<form data-bulk-select>` carries `x-data="czBulkSelect(rows)"`, and `BulkSelectScript` defines that component once,
outside the swapped region. `x` ticks the focused row (`shortcuts.js`).

Close and Reopen are buttons; Label, Assignee and Milestone are menus. Label and Assignee are tri-state: an item checked
for all or some of the selection removes, otherwise adds. Each control `hx-post`s the form to
`/{owner}/{repo}/issues/bulk` or `/{owner}/{repo}/pulls/bulk`, with `action` (`close`, `reopen`, `add_label`,
`remove_label`, `assign`, `unassign` or `milestone`), the repeated `ids`, and the argument that action needs
(`label_id`, `username`, `milestone_id`; empty clears the milestone). The form's `return` field is the list address the
user was on. `BulkService.Apply` takes at most 100 ids, skips any item outside the repository or that the action can't
change (already closed, merged), and runs the rest through the same service methods as the single-item routes, and a
close or reopen leaves its webhook, notification, activity row and PR timeline event through the same `StateEffects` the
single-item handlers call. The toast says "N updated, M skipped". A pull request is never merged here.

The handler answers an HTMX request by running the list page against `return`, so the filters and page survive, and the
buttons swap only `#bulk-view` with `hx-select`. A plain POST redirects to `return`, or to the bare list when `return`
isn't that repo's list.

**Delete** in the bar is for people who can manage the repository, and doesn't go through `BulkService`: that endpoint
takes tokens and only needs write access. The button loads a dialog into `#deletion-slot` from
`/fragments/{owner}/{repo}/issues/delete` (or `pulls`), which posts to `/{owner}/{repo}/issues/delete`. The answer names
the items that failed in a dialog of its own; see [deleting](./deleting.md).

## Templ Components

Pages and fragments are Templ components compiled into the binary; there is no startup template parsing. A page renders
with `h.render(w, r, pages.X(data))`, a fragment with `h.render(w, r, fragments.X(data))`. Components compose directly,
so a page may embed a fragment with `@fragments.X(data)`.

Conditional classes use `templ.KV`: `class={ "px-3", templ.KV("text-success", ok) }`.

## Focus After a Swap

A swap that replaces the focused element, such as a Star button that swaps `#star-button` or a sidebar toggle that swaps
its section, would drop focus to `<body>`. `static/focus-restore.js` puts it back after any swap that took the focused
element, trying in order:

1. the new element with the same `id`, or the same `data-focus-key` for a control whose id can't stay stable;
2. the selector in the trigger's `data-focus-after`, for a swap that removes the control, such as a Revoke button that
   re-renders `#tokens-list` without its row (`data-focus-after="#tokens-heading"`); a target that isn't focusable gets
   `tabindex="-1"`;
3. the control at the same position in the swapped region, so Star → Unstar and Pin → Unpin keep focus without markup.

It records the focused element on `htmx:before:request`, before `htmx-busy.js` disables and so blurs the trigger. A swap
that leaves focus where it was is not touched.

## Scripts That Act on Swapped Content

A script that enhances server-rendered markup must also run on `htmx:after:swap`, or content swapped in later (an
editor's Preview tab, a newly posted comment) stays raw. The mermaid loader in `layout.templ` is the model. On
`DOMContentLoaded` and on every `htmx:after:swap` it looks for `.mermaid:not([data-processed])`. Only when it finds one
does it load `mermaid.min.js` (once per page) and call `mermaid.run()`, so pages without diagrams never download it. A
fragment that renders markdown needs no script of its own.

A script on a page whose `#main-content` can be swapped runs again each time, so a listener it adds to `window`,
`document` or a `matchMedia` query would pile up. Such a script does one of these:

- puts its listeners on elements inside `#main-content`, which go with the page. For a window event, let Alpine own the
  listener, as `x-on:hashchange.window` on a review thread's row does. Alpine removes it with the element, because
  `#main-content` itself has an `x-data`;
- or binds once for the document behind a flag, and looks its elements up when the listener runs, as `diff-threads.js`
  and `pull-files.js` do;
- or aborts the listeners of its last run, as `identity_dialog.templ` does with an `AbortController`.

A swapped-in page also misses `load`, `DOMContentLoaded` and `alpine:init`. Watch sizes with a `ResizeObserver`, and
register a store at once when `window.Alpine` exists.

Load such scripts through `assets.URL(...)` (see `internal/assets`) so their URLs carry a content hash.

### Back and Forward

`#main-content` carries `hx-history-elt`, so after an `hx-push-url` Back and Forward fetch the page and swap only that
element; swapping `<body>` would run every layout script again. Anything outside it that depends on the page needs an
out-of-band swap both ways: `pull-switch.js` does this for `#repo-sections`. The palette reads its visit record from
`data-visit-*` on `#main-content` after each swap. After a swap that replaced the triggering element, htmx's
`ctx.sourceElement` is the new target, so keep what you need from the trigger on `ctx` beforehand.

## Keyboard Shortcuts and Drafts

`shortcuts.js` owns the site-wide single-key shortcuts and the `?` dialog that lists them. A user can turn them off
under Settings (`POST /settings/keyboard`, column `users.keyboard_shortcuts`), the WCAG 2.1.4 off-switch; `layout.templ`
then renders `<html data-shortcuts="off">` and the script ignores single keys. `markdown-drafts.js` keeps unsent
Markdown editor text in `localStorage` under the viewer, the page path and the editor id, restores it on the next visit
and clears it once the form submits; sign-out drops every draft, so a shared browser never shows one account's draft to
another. The key is taken when the page loads; `data-draft-path` on the form replaces the page path, so one draft
follows the box across a pull request's five tabs.

A list that filters, acts per row and selects many follows [list-pattern](./list-pattern.md).

## Username Fields

A field that takes a username carries `data-suggest`, and `static/name-suggest.js` shows matching names under it as
people type. The value is one of `components.SuggestPeople`, `SuggestOwners` (organizations too) and
`SuggestContributors(owner, repo)` (the teams of the repository's organization too), all answered by
`GET /search/people`. An input is filled whole; a textarea holds one name per line and only the current line is filled.
No name is preselected, so Enter submits what was typed until an arrow key picks one.

## Boxes Under a Button

`components.Popdown(id, width)` is a dialog that `popdown.js` opens under the button carrying
`components.PopdownOpener(id)`, or above it when there is little room below and more above. Below `lg` it is a modal
bottom sheet. The side is picked on opening and kept while the page scrolls. Escape, a click outside,
`[data-popdown-close]` and the button close it and keep what was typed. It fires `popdown:open` and `popdown:close`. A
failed request from inside the box shows its error in `components.PopdownError`, because the sheet's backdrop would
cover a toast.

A script can open a box beside something that isn't a button: `czPopdown.open(box, rect, back)`, where `rect()` returns
the place and `back` gets the focus afterwards. The box never covers that place. `czPopdown.place()` follows a change of
content, and `czPopdown.close(box)` closes it. The symbol box of [code navigation](./code-navigation.md) works this way.
