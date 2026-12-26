# 05: Code owners, mentions and commit credit

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 04

Spec: [../spec.md](../spec.md) (Decisions 8 and 9)

## What to build

CODEOWNERS and mentions follow a redirecting name. Noreply addresses match on the id alone.

## Acceptance criteria

- [ ] A required code owner review still blocks after the owner's rename, and the owner's approval satisfies it
- [ ] A mention of the old name notifies the account; collaborator, transfer and allowlist forms refuse the old name
- [ ] A commit with the old noreply address credits the account and stays verified
