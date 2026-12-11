# 17: Wire the saved-replies picker into the Markdown editor

Created: 2026-12-11
Category: bug
Status: done

Spec: [spec.md](../spec.md) (Stream 3: tell the right people)

Type: bug · Effort: S · Evidence: verified in code

## Evidence

- `SavedRepliesPicker` (`internal/view/fragments/saved_replies.templ:67`) exists, but no handler renders it: `ListSavedRepliesFragment` renders the settings list
- No editor references the picker or `/api/user/replies`; `components/markdown_editor.templ` has no saved-reply button

## User impact

Users can create saved replies in Settings but never insert one: the whole section produces data nothing uses.

## What to build

- [x] A toolbar button in `MarkdownEditor` loads the picker and inserts at the caret
- [x] Empty state links to `/settings#saved-replies`
- [x] Mock updated in `mockups/`

## Comments

- 2026-12-11: The first evidence line was half right: `ListSavedRepliesFragment` did render the picker for an HTMX
  request, but nothing ever sent one. The button lives in every `MarkdownEditor` (comments, issue and PR bodies, wiki,
  releases, gists). `static/saved-replies.js` fetches the picker on each open, so a reply saved in another tab appears
  without a reload, and inserts with `setRangeText` plus an `input` event so autosave and preview see the change. Menu
  keys: arrows move, Enter inserts, Escape closes and refocuses the button. The handler now returns 500 when the list
  fails instead of showing the empty state. Mocks: the button is in `markdown-editor.js` and the eight pages with
  inline toolbars, and `mockups/saved-replies.js` opens a static picker.
