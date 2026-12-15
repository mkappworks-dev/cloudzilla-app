# 01: Line-level three-way merge and conflict model

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: —

Spec: [../spec.md](../spec.md) (Resolve conflicts, Implementation Decisions)

## What to build

The service half of the resolver: say, for each conflicting path, what kind of conflict it is and, for text, which
hunks are in dispute. Nothing is rendered or written yet.

- A pure line-level three-way merge (`merge3`, in `internal/service/`): base, head and base-branch texts in, a list of
  chunks out (stable lines, or a conflict holding the merge base's, the head's and the base branch's lines with a few
  lines of context). Regions only one side changed merge silently; identical edits on both sides merge silently. It
  preserves CRLF and a missing final newline.
- `CodeService.PullConflicts(ctx, owner, repo, base, head)` → `PullConflicts{BaseTip, HeadTip, Files []ConflictFile,
  Unresolvable *Unresolvable}`. `ConflictFile` has path, kind (`text`, `binary`, `modify-delete`, `mode`), the three
  blob SHAs and sizes, and for `text` the chunks and a flag `MergedAutomatically` (no overlapping hunk). `Unresolvable`
  names the first cause the page can't express: a file against a directory, a submodule or symlink, a text file over
  1 MiB, more than 50 files.
- It reuses `mergeFilesDetailed` for the conflict set, so the list is exactly what the merge box counts. It opens the
  repository once and writes nothing.
- `docs/pr-merge.md`: a "Resolving conflicts in the browser" section start (kinds, limits) and a note that detection is
  path-level while the resolver is line-level, so a same-path file with no overlapping edit still counts as a conflict.

## Acceptance criteria

- [ ] `merge3` table tests: non-overlapping, overlapping, identical, adjacent, insert at start and end, no final
      newline, CRLF, empty file
- [ ] `PullConflicts` returns the same path set as `Mergeability.ConflictPaths` on a fixture with every kind
- [ ] Binary detection uses a NUL in the first 8000 bytes; a text file over 1 MiB and 51 conflicting files are
      `Unresolvable` with a cause
- [ ] A file with no overlapping hunk is `MergedAutomatically`
- [ ] No ref or object is written (assert the object store is unchanged)
- [ ] Docs updated
