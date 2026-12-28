# 22. Deleting a conversation is final and leaves only its number

Status: accepted, 2026-12-28

## Context

An issue, a pull request or a discussion could only be closed. People need to remove one for good when it holds personal
data, a secret or spam. Its text is also in the feed, in notifications, in stored webhook messages, in CI logs and in
images, and the next item would take the number of the newest one deleted.

## Decision

- **It is gone at once.** One transaction removes the rows and every copy. Files and Git refs follow, repeated until
  they succeed. Nothing is kept for a restore.
- **A record without text stays**: kind, number, date, who deleted it and whether it was hidden. Numbers in it are never
  used again.
- **The old address says "deleted" only to people who could see the item.** To anyone else it stays the same as a number
  never used.
- **Only administrators delete, in a browser session, after confirming who they are.** Authors can ask them to.
- **From the first deleted pull request on, a commit that no branch, tag or pull request holds is not found** for
  everyone but administrators, by the rule of
  [ADR 0020](./0020-private-branches-share-the-repository-behind-a-required-view.md).

## Considered options

- **A trash with a restore period**, as for repositories. The text would stay on the server while the page says it is
  gone, and every query would need to leave it out.
- **Removing the row and nothing else.** The feed, notifications and webhook log would keep the title and text.
- **A route in the API.** A leaked token could remove a repository's history with no way back. One can be added later;
  under ADR 0016 it could hardly be removed.

## Consequences

A mistake can be undone only from a backup, so the dialog asks for the number. Every new table that names an issue, a
pull request or a discussion has to be added to the purge, which a test checks. Emails, webhook receivers, forks, clones
and backups are out of reach.
