# 07: Commit several uploaded files as one commit

Created: 2026-12-15
Category: enhancement
Status: done
Blocked by: —

Spec: [../spec.md](../spec.md) (Multi-file upload). No UI in this ticket.

## What to build

- `service.UploadedFile{Path string; Open func() (io.ReadCloser, error)}` and
  `CodeService.CommitFiles(owner, repoName, branch string, files []UploadedFile, author GitAuthor, message string)
  (RefUpdate, error)` plus `CommitFilesOnNewBranch(…, newBranch, …)`, in `code_service_files.go` beside `CommitFile` and
  `CommitFileOnNewBranch`, sharing their branch-tip, `insertEntry`, `commitOnto` and `commitNewBranch` code (extract
  rather than copy). `CommitFile` and the single-file handler path stay as they are.
- Validation before any object is written: every path through `CleanFilePath`, duplicate targets refused, and a path that
  is a file in one entry and a folder in another (`a` and `a/b`) refused, all as one `ErrBatchInvalid` carrying the
  offending paths (a typed error the handler lists). 1–100 files; zero is an error.
- Each blob is written as its file is read, so peak memory is one file; one tree is built; one commit is made. A file
  already on the branch is replaced (as `CommitFile` does), a path colliding with an existing directory is
  `ErrPathCollision`. An empty repository's first commit creates the branch and HEAD as `CommitFile` does. All-or-nothing:
  a failure after some blobs were written moves no ref.
- An unchanged tree (every file identical to what the branch has) is `ErrFileUnchanged`.

## Acceptance criteria

- [x] One commit, one parent, with every file at its path and intermediate folders created; `RefUpdate` names it
- [x] Duplicate paths, `a` + `a/b`, a `.git` segment, `..`, an empty path and 101 files each fail with the paths named
      and no ref moved
- [x] An existing file is replaced; a file against an existing folder is `ErrPathCollision`; identical content is
      `ErrFileUnchanged`
- [x] The new-branch variant creates the branch from the tip in one commit and `ErrBranchExists` on a taken name
- [x] A 25 MB × 4 batch does not hold 100 MB (assert allocations or a bounded reader test)
- [x] An empty repository accepts a batch as its first commit
- [x] `golangci-lint` clean

## Comments

**Claude, 2026-12-15.** Done as specified, with these choices:

- The error is `*service.BatchInvalidError{Problems []BatchProblem}` (each a `Path` and a `Reason`), unwrapping to
  `ErrBatchInvalid`, so a handler can `errors.Is` it and `errors.As` the list. Zero files, more than 100, a bad path
  (`CleanFilePath`'s reason: no name, not a valid path, `.git` reserved, too long), a duplicate and an `a` + `a/b` pair
  all come back together, before any file is opened.
- The limits live in the service (`MaxUploadFiles`, `MaxUploadFileBytes`, `MaxUploadBatchBytes`) and are enforced again
  while reading, so a caller that skips its own checks still can't commit a 26 MB file or a 101 MB batch.
- `insertEntry` became a one-leaf call of a new `insertEntries`, which groups leaves by folder and writes each tree once;
  an untouched subtree keeps its hash with no write. `CommitFile` and `CommitFiles` share `branchBase` (tip and tree, or
  a valid new name) and `commitToBranch` (commit plus the empty-repository HEAD fix-up); the new-branch variants share
  `branchTipTree` and `commitNewBranch`.
- Each file is read whole into memory before its blob is written (go-git's `MemoryObject` buffers it anyway) and closed
  before the next opens. `TestCommitFiles_HoldsOneFileAtATime` commits 4 × 25 MB and asserts one open reader at a time
  and less than 50 MB of live heap when the last opens; retaining each file's bytes makes it fail.
- An empty repository's first commit points HEAD at the branch exactly as `CommitFile` does: only when HEAD is missing
  or detached, so a fresh `git init` HEAD naming another branch is left alone.
