# 01: Storage for imported discussions

Created: 2026-12-26
Category: enhancement
Status: done
Blocked by: —

## What to build

Migration (next number, 204 at 851ba85b): `imports.with_discussions`, `imported_author_id` on `discussions` and `discussion_replies`. Numbering above `repositories.number_floor` in `DiscussionStore`. `ImportItemStore` methods to add a discussion and a reply, with `importTexts` entries so image retry works. Extend `importedAuthorColumns`, account deletion, contribution counts and samples.

## Acceptance criteria

- [x] A new discussion numbers above the floor
- [x] Claim, undo and account deletion move discussions and replies
