# Recovery contact, overdue milestones, empty states and counts

Created: 2026-12-11
Category: enhancement
Status: done
Blocked by: —

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/edge-and-content-followups` | `.worktrees/fix+edge-and-content-followups` | `fix(ui): recovery contact, overdue milestones, empty-state guidance` | polish (wave 3 re-score) | M | Edge +0.4, Content +0.2, Interaction +0.1 |

## Problem

Found by the wave 3 re-score.

1. Without email, the forgot-password page names the admin username as the only contact, which a signed-out user cannot reach (Codex; `forgot-password`).
2. A milestone past its due date reads only "Open" (Claude; `milestone-detail`).
3. Some empty states are a single sentence with no next step: PR Checks, Discussions, read notifications (Claude; `pull-checks`, `repo-discussions`, `notifications-read`).
4. Counts disagree: the Repositories tab says 6 while the page says 13; the Security tab says 1 while Open says 2 (the tab omits blocked-push alerts by design, `docs/secret-scanning.md`, but nothing says so) (Claude; `account-repos`, `secret-alerts`).
5. Issue timestamps mix "Dec 10, 2026" and "Dec 10, 2026 23:07 UTC" (Claude; `issue-detail`).
6. A shared "Current password" field floats above the admin actions it gates, and the rename rows are misaligned (Claude; `admin-user`, `repo-settings`, `org-settings-admin`).

## Scope

- An instance setting for a public recovery contact (email or URL), shown on the recovery page.
- An Overdue state on milestones.
- One line of guidance and an action in each listed empty state.
- Make each tab count match its page, or label the difference ("1 open, 1 blocked").
- One date format, exact time on hover.
- Ask for the password in the identity dialog, as admin mode does; align the rename rows.

## Files

- `internal/view/pages/password_reset.templ`, `milestone_detail.templ`, `milestones.templ`, `pr_checks.templ`, `discussions.templ`, `notifications.templ`, `account_repos.templ`, `security_secrets.templ`, `admin_users.templ`, `repo_settings.templ`, `org_settings.templ`
- `docs/configuration.md` for the new setting
- matching mocks

## Acceptance criteria

- [x] The recovery page offers a reachable contact when configured
- [x] Overdue milestones say so
- [x] Listed empty states have a next step
- [x] Tab counts match or explain their pages
- [x] Mocks updated, light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-11 (wave 3 re-score): opened by ticket 22; ready-for-agent.

2026-12-11 (Claude): shipped.

- Recovery contact: an instance setting (`recovery_contact`, set under Admin settings) holding an email address or
  http(s) URL. Without email, the recovery page shows it as a link in place of the administrator usernames.
- Milestones past their due day (UTC) read Overdue, with "was due by", on the list and the detail header.
- PR Checks, Discussions and read notifications have a line of guidance and a next step.
- The account Repositories tab counts what its page lists (owned, collaborator and team repositories), not owned only.
  The Security tab keeps leaving blocked pushes out, as `docs/secret-scanning.md` decides; the page now says how many of
  its open alerts are blocked pushes, and the mock's tab count follows the same rule.
- Issue headers, comments and events show the date, with the exact UTC time on hover.
- Repository and organization renames and the admin user actions ask for the password in the identity dialog, as admin
  mode does, so the rename rows align and no shared password field floats above the actions. The other forms on those
  pages (transfer, delete, webhooks, deploy keys) keep their inline fields: each sits in its own row or dialog.
- The PR Checks and Discussions mocks have no empty state to update; read notifications, recovery, milestones, admin
  user, org settings, admin settings, security and issue mocks are updated.
