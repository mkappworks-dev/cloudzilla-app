# Recovery contact, overdue milestones, empty states and counts

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent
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

- [ ] The recovery page offers a reachable contact when configured
- [ ] Overdue milestones say so
- [ ] Listed empty states have a next step
- [ ] Tab counts match or explain their pages
- [ ] Mocks updated, light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-11 (wave 3 re-score): opened by ticket 22; ready-for-agent.
