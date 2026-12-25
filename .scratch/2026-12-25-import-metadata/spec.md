# Import issues, pull requests, wikis and releases from GitHub and GitLab

Created: 2026-12-25
Category: enhancement
Status: done

Stream 06 of v0.12.0 in the [roadmap](../../docs/roadmap/README.md)
([stream 06](../../docs/roadmap/streams/06-import-metadata.md)). Docs to read first:
[repo-import](../../docs/repo-import.md), [wiki](../../docs/wiki.md), [storage](../../docs/storage.md),
[notifications](../../docs/notifications.md), [pr-merge](../../docs/pr-merge.md).

| Branch                 | Worktree                          | PR title                                                                               |
| ---------------------- | --------------------------------- | -------------------------------------------------------------------------------------- |
| `feat/import-metadata` | `.worktrees/feat+import-metadata` | `feat(import): bring issues, pull requests, wikis and releases from GitHub and GitLab` |

Stream 05 (`/api/v1`) merges first. Only ticket 13 waits for it. At `f07f0e63` the next migration is 199 and the next
ADR is 0017 (stream 05 took 0016); check both again after each merge of `main`.

## Problem Statement

An import copies branches, tags and LFS objects. A project that moves here loses its issues, reviews, wiki and
releases, and the `#12` in its commit messages points at nothing. Most teams will not move for that price.

Bringing them over is risky in three ways. The text was written by people who may have no account here, or who never
agreed to be credited here. The source is a server we don't control, and it can lie, redirect or never stop answering.
And the job runs for hours with somebody's token.

## Solution

The import form gains four options: Issues, Pull requests, Wiki and Releases. A background job clones the repository as
today, publishes it, and then brings the rest in while people already use it. Numbers stay the same. Outside people
appear under their own names, tagged as imported, and a local account is credited only when it claims a name.

## User Stories

1. As a maintainer, I want issue 12 and pull request 13 to keep their numbers, so that old references still work.
2. As a contributor with an account here, I want to claim what I wrote on GitHub.
3. As a person with an account here, I don't want words credited to me because a server said so.
4. As a reader, I want to see that a comment was written elsewhere, by whom, and when.
5. As a maintainer, I want to open the repository while the import is still running.
6. As a maintainer, I want an import to wait out a rate limit and survive a restart.
7. As a maintainer, I want to know exactly what is missing, and to fetch only that.
8. As an operator, I want no request to reach my private network, whichever URL a comment or redirect names.
9. As the owner of a token, I want it gone when the job stops.
10. As a watcher of the owner's other repositories, I don't want hundreds of notifications.

## Implementation Decisions

### The job

- Import jobs move from memory to an `imports` table, plain Git imports and mirrors included. A row belongs to a user,
  and to its repository once that exists; it is deleted with the repository.
- Statuses: `queued`, `running`, `waiting` (rate limit), `paused` (needs a token), `done`, `failed`, `cancelled`. A
  `done` job may have problems.
- Stages: check the source, clone, publish, labels, milestones, issues, pull requests, comments, reviews, releases,
  wiki. A stage whose option is off is skipped.
- **Checking the source comes before the clone.** It validates the token, reads whether the source is private, and
  reads its highest issue and pull request numbers. A failure here fails the import and creates nothing.
- A worker holds a lease on the job and renews it, as mirrors do. After a restart, or when the lease runs out, another
  worker takes the job. During the clone it starts again in a clean directory; afterwards it continues at the page it
  stopped on.
- Each imported thing has a row in `import_items` (repository, kind, source key, local ID, state, reason, source URL),
  written in the same transaction as the thing itself. That row is what makes resuming and retrying free of duplicates.
- At most 3 imports run at once. A `waiting` or `paused` job holds no slot. A user may have 5 jobs that are `queued`,
  `running` or `waiting`.
- `import.timeout` limits the check and the clone. `import.metadata_timeout` (default `24h`, waits included) limits the
  rest. Reaching it pauses the job.
- **Cancel** during the clone creates nothing. Later it stops the job and keeps what arrived. The repository is never
  deleted.
- A job that stays paused for 7 days ends as `done` with problems.
- Failed and cancelled jobs without a repository are deleted after a day, and a user keeps at most 20 of them. Every
  other job is kept as long as its repository.

### The token

- One token serves the Git clone and the API. The form asks for no username when an option is ticked: the basic-auth
  username is `x-access-token` for GitHub and `oauth2` for GitLab.
- A token is required when any option is ticked.
- It is sealed with `internal/secretbox` under its own purpose string, and the column is set to `NULL` in the same
  statement that moves the job to `done`, `failed`, `paused` or `cancelled`.
- Without `security.secret_key` it is held in memory only, and a restart pauses the job.
- It never reaches a log, an error text, the audit log or a page. Its type prints as `[redacted]`, and errors from the
  HTTP client are stripped of their URL's query.

### Talking to the source

- `github.com` and `gitlab.com` are recognised by host. For any other host the form asks whether it is GitHub or
  GitLab. The API base is `https://api.github.com`, `<origin>/api/v3` for GitHub Enterprise, or `<origin>/api/v4`.
- Every request, for JSON, images, release files, LFS and Git, goes through `importGuard`, so each connection is made
  to a vetted address, and each redirect dials through the same check.
- **The token is sent only to the origin of the API or of the clone URL.** It is removed on a redirect to any other
  origin, subdomains included, and a page link (`Link: rel="next"`) to another origin stops the listing.
- At most 5 redirects, and never from `https` to `http`.
- An `http://` source with a token is refused unless `import.allow_local_networks` is on.
- One request at a time per job. A JSON response is capped at 32 MiB.
- The `User-Agent` names the product only: no instance address, user or repository.
- **Rate limits.** On `403` or `429`: wait for `Retry-After` if present, else until the reset time if the remaining
  count is 0 (`x-ratelimit-*` on GitHub, `RateLimit-*` on GitLab), else one minute, doubling. A wait longer than 30
  seconds puts the job in `waiting` with its time and frees the slot. A wait past the job's deadline pauses it.
- Other failures: `5xx` and network errors are tried 5 times with a growing delay, then pause the job. `401` pauses it.
  A `404` or `410` for one thing is a problem on that thing.

### Numbers

Issues and pull requests are numbered **separately** here, as on GitLab. On GitHub they share one sequence. Either way
every source number is free in its own table, so all are kept.

- `repositories.number_floor` is set when the repository is published, to the source's highest number of either kind.
  `IssueStore.Create` and `PullStore.Create` number from `GREATEST(MAX(number), number_floor) + 1`.
- So a new issue can't take the number of an old GitHub pull request, which `#41` in an old comment would then link to.
  It also means that people can open issues during the import.
- Anything numbered above the floor, or created at the source after the job started, is left out. A retry keeps the
  same limit.
- Milestones keep their numbers. GitLab group milestones become repository milestones and take the next free ones.

### References

- Rewritten into local Markdown links, outside code spans and blocks: GitLab's `!12`, and full URLs of the imported
  repository's issues, pull requests and merge requests.
- Left alone: `#12` (it already works), `other/repo#5`, URLs of other repositories, `%3` and `~label`, commit messages.
- `!12` gets an explicit link because `#12` prefers the issue when both exist.
- Closing keywords in imported text link and close nothing. If someone later edits an imported open pull request, the
  ordinary rules apply to the new text.

### Outside authors

- `imported_authors`: repository, source host, the source's account ID, login, who was offered the name, who claimed
  it, and when it was dismissed. One row per person per repository.
- `imported_author_id` is a nullable column on `issues`, `pull_requests`, `comments`, `pull_reviews`,
  `pull_line_comments`, `pull_review_threads`, `issue_events`, `pull_events` and `releases`. The row's `author_id` is
  the ghost until a claim.
- An outside name shows as `octo-alice` with an initials avatar and the tag "imported from github.com". It has no link,
  and the avatar never comes from a local account with the same name. A claimed row shows the local account, with its
  link and avatar, and keeps the tag, which then names the original author.
- `@names` in imported text render as plain text, because the local `alice` may be someone else.
- Two outside people share the ghost's ID, so "is the same person" compares `imported_author_id` as well. This affects
  the Author badge, participants, "you" labels and grouping.
- `author:alice` and "created by me" never match an outside name. A search for `author:ghost` finds the unclaimed ones.
- A deleted account at the source shows as the source shows it (`ghost`), and is never offered to anyone.

### Claims

- A name is offered to the account that has **verified** the public email address of the source profile, as its primary
  or an additional address. Commit emails, unverified addresses and suspended accounts never match. The comparison
  happens once, during the import, and the address is not stored.
- The importer is offered the name of the account their token belongs to.
- Account settings get an "Imported contributions" section: each offer with its repository, counts, links to read the
  items, **Claim** and **Dismiss**. An offer is shown, and can be accepted, only while the account can read the
  repository, so a private repository's name does not leak.
- The tag of an offered name says "This may be you" to that account and links there. No notification is sent.
- A claim sets `author_id` (and the stored name) on every item of that name in that repository, and gives ordinary
  author rights. **Undo** gives them back to the ghost. One account per name. Claims and undos are in the audit log.
- Deleting the account returns its claimed items to the outside name instead of plain "ghost".
- `pull_reviews` allows one row per account and pull request. If the claimer has already reviewed that pull request
  here, their own review stays and the imported one keeps its outside author.

### Issues and comments

- Imported with title, body, state, close reason, dates, labels, milestone, lock and pin (up to the local pin limit).
  One closed event is written with the source's date and person.
- GitLab confidential issues become private issues.
- GitLab internal notes are left out and counted in the report, because a comment can't be private here. GitLab system
  notes are left out silently.
- A title over 256 characters or a body over 1 MiB is shortened and ends with a link to the original.
- Labels keep their name, colour and description. Two labels that differ only in ways we don't store become one.

### Pull requests

- With Pull requests ticked, the clone also fetches `refs/pull/*/head` (GitHub) or `refs/merge-requests/*/head`
  (GitLab) into `refs/pull/<number>/head`. They count toward `git.max_pack_bytes`. Refs above the number floor are
  dropped.
- An open pull request whose head branch is in the repository is an ordinary one. Every other pull request (from a
  fork, or with a deleted or moved branch) reads its head from `refs/pull/<n>/head`, through the existing "head
  repository is gone" state: `head_repo_id` is `NULL` and `head_repo_label` holds the source's name.
- Such an open pull request can be reviewed, merged and closed. It can't be pushed to, it starts no Run, and once
  closed it can't be reopened.
- LFS objects of open pull requests' heads are fetched too, so that a merge doesn't bring pointers without content.
- A merged pull request gets its base and head commits from the API (`merged_base_sha`, `merged_head_sha`), its merge
  commit, date and person, so its Files and Commits tabs work. If the commits can't be found the tabs say so, as today.
- Imported pull requests join no Stack.

### Reviews

- Each outside reviewer gets one `pull_reviews` row with their last verdict, and every review summary becomes a comment
  tied to it, as reviews are stored today.
- Line comments become Review threads with replies, resolved state and the anchor blob. A thread whose line is not in
  the current diff is outdated. One whose commit is missing keeps its path and line and is outdated.
- GitHub `suggestion` blocks stay text: they can't be applied.
- **Imported verdicts never count.** Branch protection, the merge box and list badges ignore a `pull_reviews` row with
  an `imported_author_id`, claimed or not, for approvals and for requested changes alike. When the claimer submits a
  review of their own on that pull request, it replaces the row and clears the column.

### Releases

- Notes, name, tag, dates, draft and pre-release flags. Drafts stay drafts. A published release whose tag didn't arrive
  is a problem in the report and is skipped.
- Files are copied through `ReleaseAssetService` under `release.max_asset_bytes`, `release.max_assets` and the owner's
  quota. A file refused by one of them is a problem on that file only. Download counts start at 0.
- GitLab release links are copied when they point at the source's own origin. Others become a list of links at the end
  of the notes.

### Images

- Images in imported text that the source hosts are copied into attachments and their links rewritten. Hosts:
  the source's own origin, and for github.com `user-images.githubusercontent.com`,
  `private-user-images.githubusercontent.com` and `github.com/user-attachments/assets/`.
- Images anywhere else, and files that are not images, keep their links. We never fetch them.
- The attachment limits and types apply. An image that can't be copied keeps its original link and is in the report.

### Wiki

- `<repo>.wiki.git` is cloned with the same guard and token, with its history, onto `main`.
- Up to two more commits, by the importer. The first only renames pages whose names don't fit (`Setup (v2)` →
  `Setup-v2`, `guides/setup` → `guides-setup`), with a number when two names collide: page history follows a rename only
  when the text is the same. The second fixes links and images.
- Pages that are not Markdown stay in the history and are listed in the report.
- No wiki at the source is not a problem.
- If someone saved a wiki page here before the wiki arrived, the wiki is not imported and the report says so.

### Side effects

Imported records are written by the import's own store, not through `IssueService.Create` and its siblings. They cause
**no** notification, email, mention, subscription, webhook, activity event, contribution count or Run. A claimed author
is notified of later replies like any author. A test counts the rows of every side-effect table before and after.

### Limits

- `import.max_records` (default `200000`, `0` = no limit) counts everything the source lists, whether or not it is kept,
  so that a source can't go on for ever with records we ignore. Past it the import stops and ends with problems.
- Imported images and release files count toward the owner's quota as uploaded ones do.

### Retry and the report

- The report has a count per kind ("412 of 415") and a list of problems, each with its reason and source link. The
  list shows the first 500 problems and the total.
- **Retry** is offered on `paused`, `cancelled` and `done` with problems. It asks for the token again and fetches only
  what has no finished `import_items` row. It never overwrites, and never brings back something deleted here. An image
  that couldn't be copied is tried again, and only its link changes in the text as it is here by then. Images of a wiki
  are tried once.
- A retry checks the source again, asks again if the source has become private, and needs write access to the
  repository. The import stops when the person who started it loses that access.

### Pages and routes

- **Form** (`/repos/import`): the four options with a token help text per provider, the provider choice for unknown
  hosts, and a confirmation when the source is private and the new repository is public. The options and "Keep this
  repository in sync" exclude each other, because a pull mirror refuses pull requests.
- **Status page** (`/repos/import/{id}`): a row per kind, the current state in words ("Waiting for GitHub until
  14:32"), Open repository, Cancel, and the report with Retry. Visible to the importer and the repository's admins;
  404 to everyone else. It no longer redirects by itself when an option was ticked.
- **Repository banner** for everyone who can read it, while the job is unfinished: "Still importing from github.com.
  Some issues may be missing." It links to the status page for those who may see it.
- **JSON**, all under `/api/v1` and for sessions only: `POST /imports` takes `provider` and `include`
  (`issues`, `pulls`, `wiki`, `releases`); `GET /imports/{id}` adds counts, problems and the waiting time;
  `POST /imports/{id}/cancel` and `/retry`.
- Whether the source is private is known only after the first request, so the job stops there as `paused` with a
  question when the answer was not given on the form.

## Decisions (maintainer, 2026-12-25)

1. Outside authors are ghosts until the account itself claims the name; matching needs a verified local address.
2. An outside name never links to a local account, and the imported tag stays after a claim.
3. Numbers are kept, and new ones start above the source's highest of either kind.
4. `!12` and the repository's own URLs are rewritten; nothing else is.
5. Pull request heads are fetched, reviews are imported, and imported verdicts never count.
6. New repositories only, and never together with a pull mirror.
7. Jobs live in the database, with the token sealed for the job's life.
8. Metadata needs a token; rate limits are waited out without a slot; 24 hours in all.
9. Partial results are kept, with a report and a retry.
10. Confidential issues become private; internal notes are left out.
11. Only images and release files of the source itself are copied.
12. The wiki keeps its history, with one commit that adapts page names.
13. Claims live in account settings, are shown only to those who can read the repository, and can be undone.
14. The report is for the importer and the repository's admins, and is kept with the repository.
15. Cancel keeps what arrived; a job paused for 7 days ends.
16. 200,000 records at most.
17. Nothing is synced afterwards.

## Accepted costs

- Few names will be offered: most profiles show no public email. An account that registers after the import, or
  verifies its address later, is not offered anything.
- GitHub's docs don't say that a public email must be verified. Someone could set another person's address there. The
  person who owns the address would then be offered a name that isn't theirs, and can dismiss it.
- The heads of every closed pull request take disk space.
- A dump of the database during a job, together with `security.secret_key`, reveals the token.
- A project whose code was already imported has to be imported again.

## Testing Decisions

- **Fake servers only.** `httptest` servers speak the parts of both APIs we use, with invented people and projects. No
  test contacts GitHub or GitLab.
- **Token**: a hostile source redirects and paginates to a second server, which must see no `Authorization` or
  `PRIVATE-TOKEN`. Logs, errors, audit rows and pages of a failing import are searched for the token. The column is
  `NULL` after every end state.
- **Guard**: private addresses in the source, an API redirect, an image, a release file and a wiki are each refused.
- **Side effects**: every table named above is unchanged, with a watcher, a webhook, a mention and a Workflow present.
- **Restart**: the worker is stopped in each stage and at each page border; the result equals an uninterrupted run.
- **Numbers**: both providers, gaps, an issue opened during the import, and one opened after it.
- **Authors**: a local `alice` and an outside `alice`: link, avatar, mention, Author badge, `author:` and
  participants. Two outside people on one thread.
- **Claims**: unverified, additional and suspended addresses; an unreadable private repository; undo; account deletion;
  a claimer who already reviewed the pull request.
- **Approvals**: an imported approval on a protected branch does not let the pull request merge, before or after a
  claim. A new review by the claimer does count.
- **References**: a table of inputs with code spans, fences, links, look-alikes and other repositories.
- **Rate limits** with a fake clock: each header form, a wait past the deadline, a cancel while waiting.
- **UI**: router page checks, and mock and real page in both themes at 1440, 820 and 390.

## Out of Scope

- Importing into an existing repository, and any sync after the import.
- Reactions, projects, discussions, packages, CI results, assignees, requested reviewers, timeline events other than
  close and merge, forks, stars, collaborators, branch protection.
- Gitea, Forgejo and Bitbucket, and archives exported from GitHub or GitLab.
- Claiming names that match no verified address, and an admin tool that assigns names.
- `cz` commands for imports.

## Tickets

| Ticket                                       | Covers                                                          | Blocked by           |
| -------------------------------------------- | --------------------------------------------------------------- | -------------------- |
| [01](./issues/01-durable-jobs.md)            | Jobs in the database: leases, sealed token, resume, cancel      | —                    |
| [02](./issues/02-number-floor.md)            | New numbers start above the source's                            | —                    |
| [03](./issues/03-outside-authors.md)         | Outside names: storage, display, comparisons, verdicts          | —                    |
| [04](./issues/04-source-clients.md)          | GitHub and GitLab clients: guard, token, paging, rate limits    | 01                   |
| [05](./issues/05-issues-and-comments.md)     | Labels, milestones, issues, comments, references                | 02, 03, 04           |
| [06](./issues/06-images.md)                  | Images copied into attachments                                  | 05                   |
| [07](./issues/07-pull-requests.md)           | Heads, state, diffs of open, closed and merged pull requests    | 05                   |
| [08](./issues/08-reviews.md)                 | Verdicts, summaries and Review threads                          | 07                   |
| [09](./issues/09-releases.md)                | Releases and their files                                        | 06                   |
| [10](./issues/10-wiki.md)                    | Wiki history and page names                                     | 05                   |
| [11](./issues/11-report-and-retry.md)        | Problems, counts, record limit, retry                           | 06, 07, 08, 09, 10   |
| [12](./issues/12-claims.md)                  | Offers, claim, dismiss, undo, account deletion                  | 08, 09               |
| [13](./issues/13-pages-routes-and-mocks.md)  | Form, status page, banner, `/api/v1` routes, mocks              | 11, 12, stream 05    |
| [14](./issues/14-docs-and-end-to-end.md)     | ADR, docs, glossary, end-to-end run, roadmap                    | 13                   |

The options can't be reached from outside until 13, so no commit in between exposes a half-finished import.

## Comments
