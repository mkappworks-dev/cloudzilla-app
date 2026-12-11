# 04: Outdated threads

Created: 2026-12-11
Category: enhancement
Status: done
Blocked by: 02

Spec: [../spec.md](../spec.md) (Outdated threads)

## What to build

A thread follows its line across pushes, or becomes Outdated when the line is gone.

- Export `service.FileDiff`'s existing old and new blob hashes (ticket 08 needs them too; whichever lands first does
  it).
- New threads record `anchor_blob`: the head's blob for right-side threads, the merge base's for left-side ones.
- A pure re-anchoring function: (line, anchored text, current text) → new line or outdated, through a line diff.
- When the Files tab loads an open pull request, for any viewer, threads whose file blob changed are re-anchored and
  written back (`line`, `anchor_blob`) or marked `outdated_at`, with the update conditional on the `anchor_blob` it
  read. Threads on paths no longer in the diff are outdated. Migrated threads with an empty `anchor_blob` take the
  current blob without moving. Merged and closed pull requests are left alone.
- Outdated threads, and threads whose line falls outside every hunk, render collapsed above their file's first hunk
  with a pill ("Outdated", or none for the latter) and their line; those on files no longer in the diff render above
  the first file. They can still be replied to and resolved.
- Apply suggestion, single and batch, is refused with 409 when the thread is Outdated or its `anchor_blob` isn't the
  head's current blob for the path.
- Mock: an outdated thread in `pr_files.html`.

## Acceptance criteria

- [x] Re-anchoring table test: insert above, delete above, edit the line, delete the line, file emptied, identical
      text
- [x] After a push inserting lines above a thread, it shows on the moved line (service test with a test repo)
- [x] After a push editing the line, the thread is Outdated and stays so after a later push restores it
- [x] A left-side thread moves when base moves and the merge base changes (service test)
- [x] A write from an older blob doesn't overwrite a newer one (store test calling the update out of order)
- [x] A thread outside every hunk is still rendered (templ test)
- [x] Apply on an outdated or stale-anchored suggestion gets 409 and commits nothing (handler test)
- [x] Mock and real Files tab checked at 1440, light and dark (also 768 and 390; real page on a throwaway server)
