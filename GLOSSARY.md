# Cloudzilla glossary

Canonical vocabulary. Terms here are the only names used in code, docs and the UI. This file is a glossary: no
decisions, no implementation.

See [docs/](docs/) for how each area works.

## Accounts

**Instance** — one running Cloudzilla server and its database. Instance roles are `superadmin` and `user`.

**Superadmin** — an instance role: settings, SSO, accounts and invitations. There is always at least one active
superadmin.

**Admin mode** — a superadmin's time-boxed, audited access to any Repository or Organization, held per browser. Outside
it a Superadmin is a normal User there.

**User** — an individual account. Its username is a namespace that can own Repositories.

**Held name** — a former username that nobody but the account that had it can take, for a time after the rename.
**Releasing** it ends the hold and the redirects early.

**Organization** — a shared namespace that owns Repositories and has Members. Users and Organizations share one
case-insensitive name space; `/{owner}` resolves a User first, then an Organization.

**Org role** — `owner` or `member`. A `member` has no implicit access to private Organization Repositories.

**Follow** — a User's mark that they want to keep track of another User. A User cannot follow themself or an
Organization.

**Follower** — a User who follows a given User.

**Following** — the Users a given User follows.

## Repositories

**Repository** — a Git repository with its issues, pull requests, wiki and settings. Owned by exactly one User or
Organization.

**Owner** — the User or Organization a Repository belongs to; `/{owner}/{repo}` names it.

**Collaborator** — a User with an explicit Repository role: `reader`, `writer` or `admin`. Only the Owner can grant or
revoke `admin`.

**Pull request** — a request to merge a head branch into a base branch, merged by fast-forward, merge commit, squash or
rebase.

**Symbol** — a name in source code that stands for something defined, such as a function, type or variable. "Name" in
the interface.

**Definition** — a place that introduces a Symbol. **Reference** — a place that uses it. Both are matched by spelling,
so a Symbol can have several Definitions.

**Stack** — an ordered chain of open Pull requests in one Repository, each based on the head branch of the one below it.
A chain, never a tree.

**Bottom of the stack** — a Stack's first Pull request, the only one whose base branch is not another Stack member's
head branch.

**Parent** / **Child** — the Pull request directly below or directly above another in its Stack. Not "downstack" or
"upstack".

**Restack** — replaying a Child's own commits onto the current tip of its base branch, after its Parent changed or
merged.

**Needs restack** — a Child the server could not Restack (a conflict or a protected branch), waiting for someone to
resolve the conflict or Restack it locally.

**Merge queue** — the Pull requests waiting to merge into one branch, in order, each tested on top of those ahead of it.
Not "merge train".

**Entry** — one Pull request in a Merge queue, or a Stack member with those below it. It joins, leaves or **lands**: its
branch moves to its Queue commit.

**Queue commit** — the commit that an Entry would leave on the branch. The required checks run on it, and the branch
gets exactly that commit.

**Contribution level** — who can do one of four things in a Repository (open Pull requests, open issues, start
discussions, comment and react): everyone who can read it, people with write access and Approved contributors, or people
with write access.

**Approved contributor** — a User or Team that passes a Contribution level set to "approved". Not a Collaborator: it
gives no Repository role. Not on an "allow list" or "invited", which is for Private branches.

**Ban** — stops one User from changing anything in one Repository, until it is lifted. They can still read it. Not
"block", and not a suspended account, which is instance-wide.

**Delete (an issue, pull request or discussion)** — to remove it for good, with everything written on it. Only its
number is kept, and never used again. Not "close", which leaves it readable.

**Deletion request** — an author's request that an administrator delete their issue, pull request or discussion. It is
waiting until it is approved, declined or withdrawn.

**Private branch** — a branch that only its Invite list and the Repository's administrators can see. The opposite is a
visible branch: "public" is for Repositories.

**Invite list** — the Users invited to one or more Private branches of a Repository. Branches built on a Private branch
share its list. Whoever made its first branch is the list's creator.

**Publish** — to put private commits on a visible branch, by a merge or by making their Invite list visible.

**Reveal** — to make a hidden merged or closed Pull request visible.

**Branch rule** — a branch pattern and what it asks of pushes and merges to the branches it matches. "Branch protection"
is the feature.

**Tag rule** — a tag pattern and who may create, move or delete the tags it matches. "Tag protection" is the feature.

**Push rules** — a Repository's one set of limits on what a commit may bring in: largest file size, protected paths and
commit message pattern.

**Protected path** — a glob in the Push rules. Only the people and teams listed there may change a file it matches, on
any branch.

**Close reason** — why an issue was closed: `completed` or `not_planned`. A close that gives no reason, such as a
closing keyword in a merged pull request, is `completed`. Reopening clears it.

**Qualifier** — a `key:value` token in an issue, pull request, discussion or notification list's search (`label:bug`,
`author:@me`, `reason:mention`), or in a commit history search (`author:daisy`, `since:2026-03-01`, `merges:hide`), that
the server parses into a filter. Text with no qualifier matches titles, or in commit history a message holding every
word (a quoted phrase counts as one).

**Ready (pull request)** — open and not a draft (`is:ready`). It says nothing about approvals, checks or conflicts;
`review:` and `ci:` ask for those.

**Saved thread** — a notification thread the user starred. It stays in the Saved view and the read-notification sweep
never deletes its notifications until it is unsaved.

**Divergence** — how many commits a branch is ahead of another (commits it has that the other lacks) and behind it
(commits it lacks). Branches are compared with the default branch, and a count stops at a cap on a long history, read as
`N+`.

**Merge commit** — a commit with two or more parents. Its changes are read against its first parent; its second parent
is the tip of the branch it merged.

**Revert** / **Cherry-pick** — a Pull request the server makes from one new commit on a new branch: one that undoes a
merged Pull request or a commit, or one that copies a commit to another branch.

**Wiki** — a Repository's Markdown pages, stored in a separate bare Git repository named `<repo>.wiki.git`.

**Wiki revision** — one commit that changed a Wiki page's file. A reorder, which changes only `.order`, is not a
revision of any page; a rename is, and the page's revisions before it stay in its history.

**Import** — a one-off background copy of a Git repository from another host into a new Repository. From GitHub and
GitLab it can bring issues, Pull requests, the Wiki, releases and packages too, and from GitHub Discussions.

**Outside author** — a person at the source of an Import who wrote something it brought. Shown by their login and host,
never as a local account. Not "ghost", which is the account that holds their records.

**Claim** — an account taking over the records of one Outside author in one Repository, after it was offered the name.

**Pull mirror** — a read-only Repository that keeps its branches and tags equal to an upstream's on a schedule. It
starts as an Import.

**Push mirror** — a remote an ordinary Repository copies its branches and tags to, up to 10 per Repository. The opposite
direction of a Pull mirror.

## Code review

**Review request** — asking a User to review a Pull request. It stands until they submit a Review or it is withdrawn.

**Review** — a User's verdict on a Pull request: comment, approve or request changes, with an optional summary and the
comments it published. Each User has one standing verdict per Pull request.

**Pending review** — comments a User is holding back, visible only to them, until they submit them with a Review or
discard them. Not a Review request.

**Conversation** — a comment on a Pull request, a Review's summary or a Review thread, with its replies. Replies are one
level deep.

**Review thread** — a Conversation anchored to one line of a Pull request's diff, made of the comments posted on it. One
line can hold several threads.

**Resolved** — the state of a Conversation someone has marked done. It stays readable and can be unresolved. Only Review
threads count towards a merge.

**Outdated** — the state of a Review thread whose line was changed or removed by a later push. It stays readable.

**Viewed** — a reader's mark that they have read a file's changes in a Pull request, a commit or a Compare. It stops
counting as viewed when the file changes again. A Pull request's marks belong to the User. Those of a commit or a
Compare stay in the browser.

**Conflict resolution** — the one merge commit a writer makes on a Pull request's head branch, in the browser, to settle
the files both branches changed. Its parents are the head, then the base. Not a merge of the Pull request itself. For a
Pull request from a fork, it needs Edits by maintainers.

**Edits by maintainers** — the access that a Pull request from a fork can give to people who can write to its base: they
commit to its head branch, and to nothing else in the fork. Somebody who can manage the fork turns it on, and it ends
when the Pull request closes. It is not a role on the fork.

**Compare** — a read-only preview of what a head branch would add to a base branch, where the head may be in a fork of
the base's repository. It creates nothing and copies nothing; a Pull request is the thing that does.

## Releases

**Release** — the published notes and files for one git tag of a Repository. It is a draft until published, and can be
marked a pre-release.

**Release asset** — a file attached to a Release. The source archives of its tag are not assets.

**Latest release** — the Release published most recently that is neither a draft nor a pre-release.

**Download count** — how many times the Instance has started sending a Release asset to anyone.

## Large files

**LFS object** — the content of one large file kept outside Git history, named by its SHA-256 (its oid). A Repository
can read an LFS object only while it is linked to it.

**Pointer file** — the small text file committed to Git in a large file's place, naming its LFS object and size.

## Credentials

**Personal access token** — a user-created, scoped credential for the API and for Git over HTTP.

**Target** — a Repository or Organization a Personal access token is limited to. The token changes nothing outside its
targets, including where it creates Repositories.

**OAuth app token** — a scoped credential issued to a third-party application the User approved.

**Deploy key** — an SSH public key attached to one Repository rather than a User.

**Passkey** — a credential on a User's own device that signs them in or confirms an action once they unlock it with a
fingerprint, face or PIN. It works only at the Instance's hostname. Not a signing key or an SSH key.

**Device login** — the `cz auth login` flow: a code typed at `/login/device`, approved in the browser, exchanged for a
token.

## Signing

**Signing key** — a GPG key or an SSH public key a User registers to prove their commits are theirs. It is separate from
an SSH key used to authenticate, even when the key material is the same.

**Instance signing key** — the key the Instance signs server-made commits with. Held by the Instance, not by any User.

**Signature status** — what a commit's signature shows: `verified`, `partially_verified`, `unverified` or `unsigned`.

**Partially verified** — the signature is valid and its key belongs to a User, but the committer email is not one of
that User's verified emails.

**Server-made commit** — a commit the Instance writes on a User's behalf: a merge, squash, rebase, branch update, fork
sync, web edit or wiki save. Its author is the User and its committer is the Instance.

## Dependency advisories

**Advisory** — a published record of a vulnerability in some releases of a package, with its severity and, when one
exists, the release that fixes it.

**Advisory feed** — the Advisories of one package manager loaded into the Instance from an offline OSV dump, with the
time of its last sync.

## Secret scanning

**Secret scan alert** — one finding of one secret value in one Repository. Further sightings of the same value add
locations to it. It is `open` or `closed`.

**Resolution** — why a secret scan alert is closed: `revoked`, `false_positive` or `used_in_tests`, chosen by a writer,
or `rule_changed`, set by a Re-check.

**Rule mode** — what a scanning rule does with a finding: `block` the push, `alert` after it, or `off`.

**Required rule** — a scanning rule whose instance mode is the least a Repository may use, on every path.

**Custom rule** — a scanning rule an admin wrote as a regular expression, for one Repository or for the Instance.

**Re-check** — the background pass over a Repository's open secret scan alerts after a rule change. It closes those that
are no longer findings; unlike Allow, that does not silence the value.

**Push protection** — refusing a push, a merge or a new branch or tag that adds a secret, before any ref moves.

**Allow** — a writer's closing a blocked alert as `false_positive` or `used_in_tests`, so the pusher can push again and
the value stops being blocked in that Repository.

**Auto-revoked** — a secret scan alert for a Cloudzilla personal access token that the Instance deleted on finding it.

**Blocked alert** — an open secret scan alert whose every location is on a commit no ref reaches, because push
protection refused the push. It is deleted after 7 days if no ref ever reaches it.

**History scan** — the background scan of every ref of a Repository for secrets, queued at creation, after a mirror
sync, after an import and after a rule change that can find more. It alerts and never blocks.

## CI

**Workflow** — a YAML file under `.cloudzilla/workflows/` in a Repository that says when to run and which Jobs to run.

**Run** — one execution of a Workflow, numbered per Repository, for one commit.

**Job** — a named group of Steps in a Run. It runs on one Runner, in its own container, and can wait on other Jobs.

**Step** — one shell command in a Job, or a call of an Action, which stands for the Steps in it.

**Action** — a list of Steps in an `action.yml`, kept in a directory of a Repository and used by a Step with `uses`. Not
the **Actions tab**, which lists Runs.

**Reusable Workflow** — a Workflow that a Job of another Workflow calls with `uses`. Its Jobs become part of the
caller's Run.

**Source** — the Repository and commit that an Action or a Reusable Workflow comes from, on this Instance or on another
host the operator allows.

**Service** — a container a Job starts beside its own, such as a database, which its Steps reach by name.

**Output** — a named text value a Step sets for later Steps, or a Job passes to the Jobs that need it. Bigger things are
Artifacts.

**Cache** — directories a Job saves under a key for later Runs to restore. It only saves time: a Job has to pass without
it. An Artifact is a result; a Cache is not.

**Workflow token** — the credential a Job's Steps may use to call this Instance, limited by the Workflow's `permissions`
and dead when the Job ends. It acts as the user `cloudzilla-actions`. The runner has its own token, the per-job token,
which no Step sees.

**Runner** — a `cz-runner` process that claims Jobs and runs them. Registered for the Instance, one Organization or one
Repository.

**Artifact** — a named file archive a Job uploads when it finishes.

**Attempt** — one go at a Run's Jobs. A re-run adds an attempt to the same Run rather than making a new one.

**Approval required** — the state of a Run from a fork pull request until a writer approves it. Nothing runs before
then. A Run held by an Environment also waits, but says **Waiting for review** or **Wait timer**, and the Environment's
reviewers decide.

**Environment** — a named place a Job deploys to, with its own Secrets and rules: who reviews, how long to wait and
which branches and tags may deploy.

**Deployment** — a Job that reached its Environment. The live one is the last that succeeded.

**Secret** — a named value a repository admin or organization owner stores for Workflows, sealed and never shown again.
Not a secret-scanning finding.

**Actions** — the Repository tab where Workflows are run and managed. **Checks** is the pull request tab that shows the
results for one pull request. Neither is called a pipeline; that word is not used.

## Packages

**Package** — a named, versioned thing a Repository's writers publish: a container image or a set of generic files. It
lives at `{owner}/{name}`, has no visibility of its own and is readable and writable by whoever can read and write its
Linked Repository. Its Path owner may always delete it or re-link it.

**Registry** — the part of the Instance that stores and serves Packages. Docker and podman talk to its container side.

**Image** — a Package whose type is container.

**Path owner** — the User or Organization named by a Package's path, `{owner}` in `{owner}/{name}`. It keeps the right
to delete and re-link the Package even when its Linked Repository has moved to another Owner.

**Linked Repository** — the Repository a Package takes its permissions from, chosen at the first push: the Path owner's
Repository named like the image, else the one the image's source label names. A transfer can move it to another Owner;
re-linking never does.

**Pending package** — a Package created by the first upload to a new name, before its first Manifest links it. Only its
creator can see or continue it, and it expires if never linked.

**Manifest** — the content-addressed description of one image (or a multi-platform index of images), named by its
digest. A Manifest with no Tag is untagged.

**Tag** — a movable name for a Manifest, such as `v0.4.1` or `latest`. Deleting a Tag does not delete its Manifest.

**Blob** — a layer or config file an image's Manifest points to, stored once per digest.

**Package file** — one file of a generic Package version, with its own SHA-256.

## Single sign-on

**Directory** — the LDAP server an organisation keeps its accounts and groups in.

**Identity provider (IdP)** — the SAML server that authenticates a User and tells the Instance who they are.

**Group mapping** — a rule about a group kept elsewhere. A Directory group is given an instance role, and while one is,
the Directory decides the role of every LDAP account. A group at the Identity provider is given membership of an
Organization or Team.

**Synced member** — a member of an Organization or Team whom a Group mapping added, shown with an SSO badge. Sync
removes only these, and never an owner.

**Provisioned account** — an account the Identity provider manages over SCIM: it creates, updates and suspends it.

**SCIM token** — the Instance's own credential (`czs_`) that the Identity provider sends with SCIM requests. It belongs
to no User.

**Link** — a superadmin's handing an existing account to the Identity provider after SCIM met it. Never done by email
alone.

**Sync account** — the Directory identity the Instance reads groups with when no User is signing in. It is not a User.

**IdP-initiated sign-in** — a sign-in that starts at the Identity provider, so the Instance receives a response it never
asked for.

## Network access

**IP allowlist** — the Instance's list of address ranges (rules) that may reach it. With no enabled rule, every address
may.

## Tools

**`cz`** — the remote command-line client for developers. It talks to the JSON API only.

**`cz-admin`** — the operator command-line tool. It runs on the server host and reads `config.yaml` and the database.
