# 21: Keep unsent comment, issue and PR text across reloads

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent

Spec: [spec.md](../spec.md) (Stream 4: phones, touch and editors)

Type: QoL · Effort: M · Evidence: verified in code

## Evidence

- No `localStorage`/`sessionStorage` draft writes or `beforeunload` in `internal/view` or `cmd/server/frontend/static`
- 14 `location.reload()` calls on issue and PR detail and the merge box (for example `issue_detail.templ:100,197`, `pull_detail.templ:141,197,201,334`, `mergeability_box.templ:177,192,217`)

## User impact

Reopening, requesting a review or updating a branch while a comment is half-written throws the text away.

## What to build

- [ ] One draft helper on `MarkdownEditor`, keyed by URL and field, cleared on successful submit
- [ ] A `beforeunload` guard on dirty editors
- [ ] Works for new issue, new PR, comment, review summary and line comment
