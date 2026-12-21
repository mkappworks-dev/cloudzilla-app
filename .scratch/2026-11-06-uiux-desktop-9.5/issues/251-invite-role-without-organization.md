# Invite and create dialogs: role without an organization, missing rules

Created: 2026-12-22
Category: bug
Status: ready-for-agent

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex findings 39, 45 and 46; Claude shard 6 (22), shard 7
(24) and shard 8 (26). States `w11-admin-invite-dialog`, `w12-admin-invite-org-role`, `w11-admin-create-dialog`,
`w15-org-add-member-team`, `w12-org-invite-member-dialog`.

## Problem

With "No organization" selected, Role stays enabled and the help says the account joins the organization. Administrator
account creation leaves out the username rules registration shows. The organization dialogs say members need a
collaborator role on each repository, though a team can grant access.

## Scope

- Role and its help appear only with an organization
- The create dialog reuses the registration hint
- The role help names team access

## Acceptance criteria

- [ ] With no organization, the dialog shows no role
- [ ] Mock and real match in both themes
