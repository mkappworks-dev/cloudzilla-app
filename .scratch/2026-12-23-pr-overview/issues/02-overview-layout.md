# Overview and Conversation tabs

Created: 2026-12-23
Category: enhancement
Status: done
Blocked by: 01

Spec: [../spec.md](../spec.md).

## Scope

- Route, handler and page for `/{owner}/{repo}/pulls/{n}/conversation`; `pull_chrome.templ` gains the tab, and the "Jump to merge box" link goes.
- `pull_detail.templ` keeps the description, review row and the merge box or state card. The timeline, unresolved conversations and comment editor move to the Conversation page.
- Activity: the filter (entries tagged `data-activity-comment`), the order menu (newest first by default, remembered per browser), the comment box and the folded review threads.
- The long description folds.
- Every place that links to a comment on a pull request points at Conversation; Overview forwards an old `#comment-` fragment.
- `docs/pr-merge.md` (blocker strip, PR detail page) and `docs/stacked-prs.md` (Pages) describe the two tabs.

## Acceptance criteria

- [x] Overview renders no timeline and no comment editor; the summary line shows the count, the unresolved count and the last commenter
- [x] Conversation checks access the same way as the other pull request tabs
- [x] The filter and the order menu work with no request, and a posted comment appears at the end the order shows
- [x] A comment link from a notification or an old bookmark lands on the comment
- [x] `make generate-templ`, `make lint` and the page tests pass
