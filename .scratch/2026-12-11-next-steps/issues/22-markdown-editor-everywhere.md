# 22: Use the Markdown editor for line comments and the review summary

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent

Spec: [spec.md](../spec.md) (Stream 4: phones, touch and editors)

Type: QoL · Effort: S · Evidence: verified in code

## Evidence

- Plain `<textarea>`s in `fragments/line_comments.templ:72,102,238`, `components/review_dialog.templ:61`, `pages/milestone_new.templ:66` and `mergeability_box.templ:290`
- Paste-to-upload keys off `[data-md-editor]` (`layout.templ:437`), so it does nothing there; the toolbar has only bold, italic, code and link

## User impact

No screenshots or preview in review comments, where they help most.

## What to build

- [ ] A compact `MarkdownEditor` variant used in those places
- [ ] Toolbar gains quote, list and task list
- [ ] Mocks updated
