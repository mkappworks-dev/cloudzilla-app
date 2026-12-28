# 04: Answer a lookup

Created: 2026-12-28
Category: enhancement
Status: ready-for-agent
Blocked by: 03

Spec: [../spec.md](../spec.md) (Answering; Private branches)

## What to build

- The service method, with a `RefView`, ordering, families, limits and the reasons for a partial answer.
- The same-folder answer for too large, busy and visitors, and the visitor rule.

## Acceptance criteria

- [ ] A hidden commit is `ErrRefNotFound`, as a missing one is
- [ ] A name found only on a hidden branch never appears, is never counted, and doesn't change the progress
- [ ] Making a branch private or visible changes the next answer without a rebuild
- [ ] A rename answers from the right commit on both sides; a fork pull request works
- [ ] Ordering, limits and the visitor rule are tested
