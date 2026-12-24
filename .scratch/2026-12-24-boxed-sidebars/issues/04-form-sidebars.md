# Create, edit and import forms use sidebar cards

Created: 2026-12-24
Category: enhancement
Status: ready-for-agent
Blocked by: 01

Spec: [../spec.md](../spec.md). Mocks: `issue_new.html`, `pull_new.html`, `discussion_new.html`, `milestone_new.html`, `release_new.html`, `new_repo.html`, `repo_import.html`, `repo_fork.html`, `new_organization.html`, `gist_new.html`, `gist_edit.html`.

## What to build

Use the grouped card for the fields or help text beside each form: `issue_new.templ`, `pull_new.templ`, `discussion_new.templ`, `milestone_new.templ`, `release_new.templ`, `repo_new.templ`, `repo_import.templ`, `repo_fork.templ`, `new_organization.templ`, `gist_new.templ` and `gist_edit.templ`.

## Acceptance criteria

- [ ] Fields or help text sit in one grouped card
- [ ] Values picked in the sidebar are still submitted, and kept when the form comes back with an error
- [ ] The phone drawer that sums up an issue's or pull request's fields still works
- [ ] Matches its mocks in light and dark at 1440, 820 and 390, with no sideways scroll
