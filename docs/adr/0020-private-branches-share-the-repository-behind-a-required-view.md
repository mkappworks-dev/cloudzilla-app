# 20. Private branches share the repository behind a required view

Status: accepted, 2026-12-27

## Context

A private branch and its pull requests are visible only to the people invited. Git has no permissions inside a
repository: every object lies in one store, and the server handed out any stored commit to whoever could read the
repository and knew its SHA. More than a hundred methods read that store, and later features will add more.

## Decision

- **Private branches stay in the one Git repository.** Which branches are private is in the database.
- **Every method that reads Git data takes a `RefView`** in place of an owner and a name. It says what one viewer sees,
  and its zero value sees nothing, so a reader that forgets the rule doesn't compile and one that gets it wrong shows
  too little.
- **Reading a commit by SHA asks whether something visible holds it**, in a repository that ever had a private branch.
  Other repositories answer as before, at the cost of one lookup.
- **What the server records decides, not what a client sends.** The heads of a pull request before a force-push are in
  their own table, because the SHA on a review is the client's.

## Considered options

- **A second, hidden repository for private branches**, as GitHub does for security advisories. The object stores can't
  leak into each other, but every page, Run, Stack and merge would have to work across two repositories, and a branch
  could not become private or visible without moving.
- **Hiding only the names.** A SHA from a build log, an email or a closed tab would still open the code.
- **A check in each handler.** It works until the first new handler that leaves it out.

## Consequences

Links to commits that nothing visible holds, such as those a force-push left behind, stop working for people who don't
manage a repository once it has had a private branch. Opening an old commit by SHA walks the history the first time.
`FullView` skips the rule for the server's own work, so each new use of it needs a reason in review.
