# 06: Delete several issues or pull requests

Created: 2026-12-28
Category: enhancement
Status: done
Blocked by: 04

Spec: [../spec.md](../spec.md)

## What to build

- `delete` in `BulkService`, for people who can manage, with one confirmation and a typed count.

## Files

- `internal/service/bulk_service.go`, `internal/handler/bulk_handler.go`, the two list pages

## Acceptance criteria

- [x] 100 at most; a failure leaves the others deleted and is named
- [x] A whole Stack can be deleted at once
