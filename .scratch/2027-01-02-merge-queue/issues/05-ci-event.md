# 05: The `merge_group` event

Created: 2027-01-02
Category: enhancement
Status: ready-for-agent
Blocked by: 04

Spec: [../spec.md](../spec.md) (CI, Fork pull requests)

## What to build

- Parse `merge_group` with `types: [checks_requested]`; create the Run for a queue commit.
- No secrets, a token that only reads and no cache when the commit holds a fork's changes. Clone from the base repository.
- Caches are read and never saved. The Run queue's limit leaves these Runs alone.

## Acceptance criteria

- [ ] A fork's entry gets no secret, no write permission and no cache
- [ ] A Run of the event is filtered and labelled on the Actions tab
- [ ] An environment limited to branches refuses it
