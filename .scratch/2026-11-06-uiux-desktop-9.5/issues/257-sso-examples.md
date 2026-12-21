# SSO template examples vanish while typing

Created: 2026-12-22
Category: bug
Status: ready-for-agent

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex finding 47; Claude shard 3 (32). States `sso-settings`.

## Problem

LDAP filters and mappings show their syntax only as faint placeholders, gone once you type. "0" in Sync every reads as a
placeholder, and the help is long and small.

## Scope

- Examples sit under the fields
- Say what 0 means beside the field

## Acceptance criteria

- [ ] An example stays visible while its field has text
- [ ] Mock and real match in both themes
