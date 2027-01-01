# 03: Storage and the branch rule's settings

Created: 2027-01-02
Category: enhancement
Status: ready-for-agent
Blocked by: 02

Spec: [../spec.md](../spec.md) (Turning it on, Storage)

## What to build

- Migration `225`, the models and the stores; `DeletionStore.Purge`.
- The switch and its two numbers in the rule's form, the API and the settings file.
- `mergePull` refuses a direct merge into a branch with a queue, apart from an audited admin bypass.

## Acceptance criteria

- [ ] `422` without a required check, and for numbers out of range
- [ ] Every direct merge path is refused, Stacks included
- [ ] The settings file carries the three settings
