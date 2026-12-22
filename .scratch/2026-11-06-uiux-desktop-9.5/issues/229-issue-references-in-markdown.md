# `#N` is not linked in issues, pull requests and comments

Created: 2026-12-22
Category: bug
Status: done

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Claude shard 3 (9). States `pull-unresolved-threads-2`,
`new-issue`.

## Problem

"Closes #2" is plain text in a pull request description, while the editor promises "`#` links issues/PRs". Bodies and
comments go through `markdown.RenderCtx`; only project cards use `markdown.RenderWithRefs`. One reviewer found it;
confirmed in the code.

## Scope

- Issue and pull request bodies and comments link `#N` when that number exists in the repository, through
  `RenderWithRefs`
- Discussions follow, since their editor makes the same promise; release notes and gists stay out unless theirs does
- Code spans, code blocks and existing links stay as they are

## Acceptance criteria

- [x] "Closes #2" links to issue 2 in the page and in the fragment returned after an edit
- [x] A number with no issue or pull request stays plain text
- [x] Mock and real match in both themes

## Notes

- Line comments and discussion replies link too, on the page and in the fragments returned after a write.
- A number that belongs only to a private issue the viewer cannot see stays plain text.
- Left out: release notes, gists, wiki pages and milestones, whose editors do not promise links; review summaries, which
  render as plain text; and the editor's Preview tab, which does not know its repository and does not link mentions
  either.
