# 17. Outside authors are ghosts until an account claims them

Status: accepted, 2026-12-25

## Context

An import brings text written by people at GitHub or GitLab. Some of them have an account here. The source is a server
that Cloudzilla doesn't control, and the person who runs the import can be the one who runs that server.

## Decision

- **Nobody is credited without their consent.** An imported record belongs to the ghost user, with a reference to an
  Outside author: a login, a host and the source's account ID, once per repository.
- **An outside name never links to a local account**, not even to one with the same name. `@alice` in imported text is
  not a mention.
- **A name is offered, not assigned.** The offer goes to the account that has verified the email address on the source's
  profile, or to the importer for the account of their token. Only that account sees it, and only while it can read the
  repository.
- **A claim covers one name in one repository**, gives an author's rights, and can be undone. The tag that says where
  the record comes from stays.
- **Imported verdicts never count.** An imported approval or requested change is a record of what happened elsewhere,
  also after a claim.
- **An offered name is enough to be the author when it takes rights away.** The account can't approve that person's pull
  requests, even if it never claims the name or dismisses the offer. Only a claim gives rights.

## Considered options

- **Matching by email automatically.** Anyone could run a fake source that puts words in a colleague's mouth here.
- **Matching by login.** `alice` there and `alice` here are often two people.
- **Placeholder accounts for each outside person.** They would show up in searches, mentions and account counts, and
  would hold names that people may want to register.
- **An admin assigns names.** That puts the consent with the wrong person. It can be added later as a second way to
  offer.
- **Letting claimed approvals count.** The source could then decide what merges into a protected branch.

## Consequences

Few names will be offered, since most profiles show no public email, and most imported records stay with their outside
name. The address on a source's profile is only as good as the source: the wrong person can be offered a name, and by
claiming it can read that author's private issues in a repository they can already read. "Is this the same person" has
to compare the Outside author as well as the account, because all of them share the ghost's ID.
