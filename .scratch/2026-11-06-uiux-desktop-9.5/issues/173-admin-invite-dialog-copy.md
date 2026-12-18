# Admin invite: placeholder org, silent confirmation

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 12 re-score (audit.md, "Wave 12 re-score"): Codex finding 8 and Claude shard 6 finding 2 (`w12-admin-invite-org-role`, `w12-admin-invite-link-created`).

## Problem

The Organization field's placeholder `acme-corp` looks like an entered value, Owner gets the same help as Member, and "Invitation link created" names neither the address nor the organization and role the link grants.

## Scope

- Placeholder "Organization name (optional)"; Role help says what Owner adds
- The created state repeats the address, organization and role above the link

## Acceptance criteria

- [ ] An empty Organization field cannot be mistaken for a value
- [ ] The confirmation names recipient, organization and role; mock and real match in both themes
