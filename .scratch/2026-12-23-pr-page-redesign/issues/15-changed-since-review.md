# Files changed since your review

Created: 2026-12-23
Category: enhancement
Status: ready-for-agent
Blocked by: 13, 14

Spec: [../spec.md](../spec.md).

## What to build

After you review, the page tells you which files have changed since. Files changed carries a blue “1 changed” tag, the
sidebar says the same, and one click narrows the diff to those files.

## Scope

- Compare the viewer's `pull_reviews.commit_sha` with the head: a file counts when it is in the diff and its blob
  differs between the two commits. Compute it in `CodeService` from the two trees, without a diff.
- The sidebar row reads “1 changed file”, “Your review is up to date” or “Not reviewed yet”. No tag for an author, a
  reader, or someone who hasn't reviewed.
- A review with an empty `commit_sha`, or whose commit can no longer be read after a force push, shows “The branch
  changed since your review” with no count and no filter.
- “N changed since your review” on Files changed sits in the panel from ticket 14 and narrows the list, the diff and
  Previous and Next. `?show=changed` opens with it on.
- A base branch merged into the head can change a file in the diff. That counts, because the reviewer has not seen it.

## Acceptance criteria

- [ ] Submitting a review clears the tag on every tab
- [ ] A push that reverts to the reviewed content clears it too
- [ ] The tag costs no diff on tabs that don't draw one
- [ ] Service tests cover a push, a restack, an update from base, a deleted file, a rename and an unreadable commit
