# 17: Wire the saved-replies picker into the Markdown editor

Created: 2026-12-11
Category: bug
Status: ready-for-agent

Spec: [spec.md](../spec.md) (Stream 3: tell the right people)

Type: bug · Effort: S · Evidence: verified in code

## Evidence

- `SavedRepliesPicker` (`internal/view/fragments/saved_replies.templ:67`) exists, but no handler renders it: `ListSavedRepliesFragment` renders the settings list
- No editor references the picker or `/api/user/replies`; `components/markdown_editor.templ` has no saved-reply button

## User impact

Users can create saved replies in Settings but never insert one: the whole section produces data nothing uses.

## What to build

- [ ] A toolbar button in `MarkdownEditor` loads the picker and inserts at the caret
- [ ] Empty state links to `/settings#saved-replies`
- [ ] Mock updated in `mockups/`
