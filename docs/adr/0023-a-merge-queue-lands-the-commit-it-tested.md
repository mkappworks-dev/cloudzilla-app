# 23. A merge queue lands the commit it tested

Status: accepted, 2027-01-02

## Context

Two pull requests can each pass their checks and still break the base branch together. Updating each branch before its
merge prevents that, but every merge by somebody else starts the wait again. A queue tests pull requests in the order in
which they will merge. What it tests, and whose rights it uses while nobody is looking, decide what it can promise.

## Decision

- **The commit is built once.** Landing moves the branch to that commit with a compare-and-swap, and merges nothing
  again.
- **The same files aren't tested twice.** An entry whose commit has the files of its own head uses the checks of that
  head.
- **The person who added the entry answers for it.** Their rights and the branch rule are checked again right before
  landing. The queue never uses an admin bypass.
- **Nobody merges past the queue**, except an admin whose rule allows a bypass. At least one required check is needed.
- **A failure counts only for the first entry.** Until an entry is first, one ahead of it can be the cause.
- **An entry isn't built on commits that its readers can't see, nor beside a fork's code when it has secrets.** It
  waits.

## Considered options

- **Testing a preview and merging again at landing.** The branch would get another commit than the tested one, with
  another date and signature.
- **Testing every entry, also with unchanged files.** It would give each commit on the branch its own results. It would
  also double the CI time in the common case, where a pull request is up to date and alone in the queue.
- **Several pull requests in one Run.** It saves CI time, but a failure doesn't say which one caused it.
- **An error for a direct merge that turns into queueing.** A script would take the `200` for a merge.

## Consequences

A commit whose files were tested on the head has no results of its own from before the merge. A check of the commit
message hasn't read the final one. A fast-forward isn't possible through a queue, so a rule that requires signed commits
needs an instance signing key. A fork's entry holds back those of the repository behind it.
