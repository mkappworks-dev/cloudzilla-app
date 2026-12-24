# Release, package, alert, run, commit and conflict pages use sidebar cards

Created: 2026-12-24
Category: enhancement
Status: ready-for-agent
Blocked by: 01

Spec: [../spec.md](../spec.md). Mocks: `release_detail.html`, `package_detail.html`, `security_secret_alert.html`, `actions_run.html`, `commit.html`, `pr_conflicts.html`, `home.html`.

## What to build

Use the shared cards on `release_detail.templ`, `package_detail.templ`, `security_secret_alert.templ`, `actions_run.templ` and `pull_resolve_conflicts.templ`. `commit.templ` only needs the heading style of its Files changed list. Overview's sidebar cards (`home.templ`) go from `gap-6` to `gap-4`.

## Acceptance criteria

- [ ] Release, package and secret alert use the 280px column and `gap-8`
- [ ] The run page boxes its job list, and it still refreshes while a run is going
- [ ] Resolve conflicts boxes Commits and Conflicting files
- [ ] Publish, pre-release and delete keep their dialogs and permissions
- [ ] Matches its mocks in light and dark at 1440, 820 and 390, with no sideways scroll
