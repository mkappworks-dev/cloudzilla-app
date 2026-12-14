# Forms that ticket 85's conventions didn't reach

Created: 2026-12-14
Category: enhancement
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-9-forms-and-content` | `.worktrees/fix+wave-9-forms-and-content` | — | polish (wave 9 findings) | S | Visual +0.1, Interaction +0.1 |

## Problem

Ticket 85 settled creation forms on a red star per required label, one "* Required" note above the buttons, and the
primary button first with a ghost Cancel, left-aligned. New repository, new issue, new file, new milestone, new
discussion and new pull request follow it (`new-repo`). These don't:

- Import a repository: stars on three labels, no "* Required" note, "Cancel | Begin import" right-aligned (`repo-import`).
- Create a new fork: stars on two labels, no note, "Cancel | Create fork" right-aligned (`fork`).
- Draft a new release: a starred Tag, no note, "Cancel | Save draft | Publish release" right-aligned (`new-release`).
- New gist and Edit gist: the note is there, but "Create gist | Cancel" and "Save changes | Cancel" sit on the right
  (`new-gist-markdown`, `edit-gist`).
- Wiki new and edit pages: Cancel is an outline button where every other form has a ghost one (`edit-wiki-page`).

Import and fork sit one click from New repository, so the two layouts are seen side by side.

## Scope

- Apply the ticket 85 convention to the five forms above: `components.RequiredNote` where a label is starred, primary
  first, ghost Cancel, left-aligned. The release form keeps Save draft as a secondary between them.
- Settings forms (account profile, repository and organization settings) keep their right-aligned Save: they edit an
  existing record in a card, which is the settings convention, not a creation form. Leave them.

## Acceptance criteria

- [x] The five forms match New repository's footer and required-field note
- [x] `repo_import.html`, `repo_fork.html`, `release_new.html`, `gist_new.html`, `gist_edit.html`, `wiki_new.html` and
      `wiki_edit.html` in `mockups/` updated, checked at 1440 in light and dark

## Verification

Throwaway server at 1440 in light and dark: each form beside New repository.

## Comments

2026-12-14 (wave 9 re-score): opened by ticket 22.

2026-12-14 (implemented): import, fork, new release, gist new/edit and wiki new/edit now carry one `components.RequiredNote` above a left-aligned footer: primary first, ghost Cancel (the release form keeps Save draft between them). The gist footers dropped their right-aligned `justify-between` row; the wiki forms only needed Cancel changed from outline to ghost. Settings forms untouched. The seven mocks follow, checked at 1440 in light and dark.
