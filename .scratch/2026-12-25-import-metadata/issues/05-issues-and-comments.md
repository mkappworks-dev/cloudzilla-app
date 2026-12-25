# 05: Labels, milestones, issues and comments

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 02, 03, 04

Spec: [../spec.md](../spec.md) (Issues and comments, References, Side effects)

## What to build

- An import store that writes records with their numbers and dates, each with its `import_items` row in one transaction.
- Labels, milestones, issues and issue comments from both providers.
- The reference rewriter, working on parsed Markdown rather than on text.

## Files

- New `internal/store/import_item_store.go`, `internal/service/import_records.go`, `internal/markdown/` (rewriter)
- `internal/db/migrations/`

## Acceptance criteria

- [ ] Numbers, dates, states, close reasons, labels, milestones and locks match the source
- [ ] A stop at any page border and a resume give no duplicate and no gap
- [ ] A confidential issue is private; an internal note is absent and counted
- [ ] `!12`, own URLs, code, other repositories and look-alikes behave as in the spec
- [ ] No notification, email, subscription, webhook delivery, event or Run is created, with a watcher, a webhook and a Workflow present
- [ ] Records created after the start, or above the floor, are left out
