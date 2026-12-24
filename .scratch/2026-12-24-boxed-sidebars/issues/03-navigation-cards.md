# Left navigation sits in a card

Created: 2026-12-24
Category: enhancement
Status: done
Blocked by: 01

Spec: [../spec.md](../spec.md). Mocks: `pulse.html`, `contributors.html`, `dependencies.html`, `settings.html`, `account_settings.html`, `org_settings.html`, `admin_settings.html`, `sso_settings.html`, `repo_settings_ci.html`, `org_profile.html?tab=teams&team=platform`, `wiki.html`, `notifications.html`, `releases.html`.

## What to build

Box the desktop navigation of `components/insights_frame.templ`, `components/settings_sidebar.templ` (repository, account, organization, team and admin settings), `wiki_shared.templ`, `notifications.templ` and the version list of `releases.templ`. "Danger zone" becomes a red heading under a line across the card.

## Acceptance criteria

- [x] Every left navigation is 224px wide and boxed from `lg`, or `md` on notifications
- [x] Below that, pickers and strips look and work as before
- [x] `static/settings-sections.js` still shows one section at a time and marks the current one
- [x] New page and Reorder pages sit in the wiki card's footer, and reordering still saves
- [x] Matches its mocks in light and dark at 1440, 820 and 390, with no sideways scroll
