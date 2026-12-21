# `#N` is not linked in issues, pull requests and comments

Created: 2026-12-22
Category: bug
Status: ready-for-agent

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

- [ ] "Closes #2" links to issue 2 in the page and in the fragment returned after an edit
- [ ] A number with no issue or pull request stays plain text
- [ ] Mock and real match in both themes
