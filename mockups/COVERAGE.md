# Mock coverage

Which real pages (`internal/view/pages/*.templ`) have a mock, and which do not. Checked against the router and templates
in December 2026; update it when a mock is added.

## Pages with no mock

| Real page               | Route                                    | Notes           |
| ----------------------- | ---------------------------------------- | --------------- |
| `setup.templ`           | `/setup`                                 | First-run setup |
| `oauth_authorize.templ` | `/oauth/authorize`                       |                 |
| `device_login.templ`    | `/login/device`, `/login/device/confirm` |                 |

## CI mocks

`actions_status_icons.html` has no page of its own: it collects the CI status icon shown in a commit-list row, the PR
header and the file tree. `commits.html`, `tree.html` and `pr.html` carry the icon. The commit list has a mix of states,
and the tree's last-commit row shows success. `pr.html#ci=` shows it under the title, in words ("CI passed").
`pr_checks.html` draws one Run card per Run with its Jobs, then an "Other statuses" card for external CI.

## Pages covered by a differently named mock

| Mock                                                    | Real page                                                                         |
| ------------------------------------------------------- | --------------------------------------------------------------------------------- |
| `actions.html`, `actions_run.html`                      | `actions.templ`, `actions_run.templ`                                              |
| `actions_environments.html`, `actions_environment.html` | `actions_environments.templ`                                                      |
| `repo_settings_ci.html`                                 | `ci_settings.templ`, `ci_caches.templ`                                            |
| `repo_settings_environment.html`                        | `CIEnvironment` in `ci_environments.templ`                                        |
| `admin_runners.html`                                    | `admin_runners.templ`                                                             |
| `pr.html`                                               | `pull_detail.templ`                                                               |
| `project.html`, `project_board.html`                    | `projects.templ`, `project_detail.templ`                                          |
| `profile.html`, `org_profile.html`                      | `user.templ`, `org.templ`                                                         |
| `owner_packages.html`                                   | The Packages tab of `user.templ` and `org.templ`, `owner_packages.templ`          |
| `settings.html`, `account_settings.html`                | `repo_settings.templ`, `settings.templ`, `username.templ`                         |
| `new_repo.html`                                         | `repo_new.templ`                                                                  |
| `my_repositories.html`, `my_pulls.html`                 | `account_repos.templ`, `account_pulls.templ`                                      |
| `my_issues.html`, `attention.html`                      | `account_issues.templ`, `account_attention.templ`                                 |
| `wiki*.html` (nine pages)                               | `wiki_page.templ`, `wiki_shared.templ`, `wiki_history.templ`, `wiki_search.templ` |
| `discussion_detail_locked.html`                         | The locked state of `discussion_detail.templ`                                     |
| `issues_closed.html`, `*_closed/answered`               | Tab states of the list pages                                                      |
| `issues_filtered.html`                                  | `issues.templ` with filter chips and a menu open                                  |
| `signup_complete.html`                                  | `RegisterComplete` in `signup.templ`                                              |
| `forgot_password.html`, `reset_password.html`           | `ForgotPassword`, `ResetPassword` in `password_reset.templ`                       |
| `repo_packages.html`                                    | `packages.templ`                                                                  |
| `pull_new.html`                                         | `pull_compare.templ`                                                              |
| `settings.html`                                         | The push mirrors card, `push_mirrors.templ`                                       |
| `settings.html`                                         | The tag protection and push rules cards, `repo_rules.templ`                       |
| `admin_user.html`                                       | `AdminUser` in `admin_users.templ`                                                |
| `admin_repositories.html`, `admin_organizations.html`   | `admin_repos.templ`, `admin_orgs.templ`                                           |
| `pr_conflicts.html`                                     | `pull_resolve_conflicts.templ`                                                    |
| `compare.html`                                          | `compare.templ`                                                                   |

## States with no mock

Mocks show the happy path. These real states are not drawn:

- **Empty states.**
  - Issue and PR lists with no match ("No open issues match these filters.").
  - A repo with no commits as a reader sees it ("This repository is empty."), and an empty directory.
  - No releases, no milestones, no projects, no wiki page ("This wiki has no Home page yet.").
  - Empty discussion and PR lists, and no checks (the curl example).
- **Security tab states.** `security_secrets.html` and `security_secret_alert.html` switch states with `?state=`. They
  don't draw the type filter's narrowing, a filtered empty list ("No open alerts of type …") or a second page of alerts.
  The alert page of a Cloudzilla token (no Allow menu) isn't drawn either.
- **List notices.** Lines under a list's search field (`ListFilterBar`'s `Notices`):
  - A token such as `sort:comments-desc` was searched as text.
  - An unknown key such as `bogus:value` was searched as text, shown only when nothing matched.
  - A page past the end (`?page=2` on a one-page list) shows the last page and says so.
- **Sign-in without Google.** `login.html` and `register.html` draw "Continue with Google" and its divider. An instance
  without Google OAuth configured shows neither.
- **Read-only and signed-out views.** No Edit, Delete or Manage controls; "Sign in to reply."; a locked issue the viewer
  cannot comment on. Also the `pr.html` merge box's lock line ("Only collaborators with write access…") in place of
  Merge and Close.
- **Private branches.** `refs.html` has the New branch switch, the Invite list (a sleeping invite included), Make
  private and Make visible. `pr.html#vis=private` has the badge, "Visible to", the publishing merge and, with
  `&pr=merged`, Reveal. `pulls.html` and `actions.html` have one private row each, `notifications.html` an invite, and
  `settings.html` the notes on webhooks and push mirrors. `?as=admin|invited` changes who looks, and `?archived=1` shows
  the list of an archived repository. A refused Make private is a toast and isn't drawn. Not drawn: making a branch
  private that a mirror already copied, and a merge that waits for a code owner who isn't invited.
- **Code navigation.** A click on a name in `blob.html`, `blame.html`, `commit.html`, `compare.html` and `pr_files.html`
  opens the symbol box, and `s` or Find symbol the name field.
  `?symbols=results|several|definition|loading|reading|large|busy|own-busy|none|file-large|limited|error` opens one
  state of the box. The field also suggests names from the repository, and `repo.html` and `tree.html` have it too:
  `?symbols=find|find-results|find-words|find-reading|find-large|find-busy|find-none|find-limited|find-error`. Its
  repository is a fixed list of about twenty names, so typing `pars`, `pCF`, `conf` or `get` finds something. A few
  names have real sample results (`PageBlob`, `New`, `Get`, `RequireScope`, `Scopes`); every other name shows one sample
  use. Opening a result marks its line and the name in it.
- **Page width.** From 1500px a button in the header of `blob.html` lets the page use the whole window. `?wide=1`.
- **File outline.** `blob.html` lists the open file's names, or a Markdown file's headings, from Outline or `o`. The
  list is a column from 1280px, a box from 1024px and a sheet below. `code_service.go` has the long sample.
  `?outline=open|filter|loading|partly|cut|none|large|skipped|busy|limited|error` opens one state.
- **Merge queue.** `queue.html` draws a failed entry behind another, a Stack, a private entry and a fork's.
  `?state=empty|untested|none` and `?role=reader|admin` change it. `settings.html?queue=untested|edit` draws the warning
  on the branch rule and its dialog.
- **Pull request states.** `pr.html` opens on the middle pull request of a Stack. Its Mock state button changes the
  state, the viewer, the merge box and the rest. It keeps the choice in the address, so hashes combine with `&`.
  `pr_files.html` has one too.

  | Hash                                                                                                | Draws                                                                                                                                         |
  | --------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------- |
  | `#pr=open\|draft\|merged\|closed`                                                                   | The state; closed ends with a card that offers Reopen to a writer                                                                             |
  | `#merge=ready\|needs\|rules\|checks-pending\|failing\|changes\|conflicts\|auto\|push-rules`         | The merge box. `rules` is held by rules beyond reviews and checks, `push-rules` a fork's pull request a push rule refuses                     |
  | `#merge=stack\|stack-blocked\|stack-behind\|stack-restack`                                          | A Stack: ready, a failing check below, out of date, a restack the server couldn't do                                                          |
  | `#merge=queue\|queue-pending\|queue-armed\|queue-waiting\|queue-testing\|queue-held\|queue-removed` | On a branch with a merge queue: ready to add, when ready, auto-merge on, not tested yet, being tested, failed behind another, left the queue  |
  | `#merge=stack-restack&restack=local`, `#merge=checks-pending&restack=done`                          | A conflict the page can't handle; the timeline entry after a restack                                                                          |
  | `#viewer=reviewer\|author\|readonly`, `#manage=yes`                                                 | Who looks; `manage` is a repo admin or owner, who gets Dismiss review                                                                         |
  | `#ci=success\|failure\|running\|none`                                                               | The CI label under the title and the row of checks that aren't required                                                                       |
  | `#branch=delete\|restore`                                                                           | On a merged pull request, the card that offers Delete or Restore branch                                                                       |
  | `#head=fork\|hidden`                                                                                | A head in another repository, or in a private fork the viewer can't read                                                                      |
  | `#edits=on\|stuck`                                                                                  | With `#head=fork` or `hidden`: the author allowed edits by maintainers. In `stuck` this viewer can't push now. `viewer=author` has the switch |
  | `#tab=overview\|conversation`, `#desc=long`, `#size=many`                                           | The tab; a long description; every sidebar list filled (with `&merge=stack`, a Stack of nine)                                                 |
  | `#refused=yes`                                                                                      | The server refuses what the merge dialog's button asks, and the dialog says why                                                               |
  | `#review=changed\|current\|none`, `#pending=yes`                                                    | The viewer's own review; pending comments                                                                                                     |
  | `#pull=340\|341\|342`                                                                               | A member of the Stack, up to 348 with `&size=many`                                                                                            |

  Not drawn:

  - a dismissed review's timeline entry;
  - the Commits tab of a merged pull request whose diff was never recorded;
  - a Ready box with nothing to note;
  - leaving a Stack;
  - a rewritten branch below;
  - a member above the Bottom that conflicts with the base;
  - the Try again button shown once a restack conflict is gone.

- **Files changed.** `pr_files.html` works on its sample threads: reply, resolve, delete, start a thread and tick Viewed
  all keep the counts in step. An Outdated thread sits in `docs/api-reference.md`.

  | Hash                                           | Draws                                                                                         |
  | ---------------------------------------------- | --------------------------------------------------------------------------------------------- |
  | `#show=changed`, `#show=files`                 | Only what is new since the viewer's review, or those files whole                              |
  | `#show=changed&since=all`                      | Every case of it: a file left out, one shown whole, one only `main` changed, one that is gone |
  | `#from=5d2e8c1&to=3b1f7da`, `#to=3b1f7da`      | One commit, and everything up to one. `#to=0000000` is a commit a force push removed          |
  | `#from=5d2e8c1&to=9c8e2a4&since=all`           | A range with a file `main` also changed and one the commits undid                             |
  | `#files=many`, `#unresolved=5`, `#pending=3`   | 128 files (four with a diff), five open threads, a pending review (count only)                |
  | `#blocked=many`                                | Several blockers and the Conflict marks; also on Commits and Checks                           |
  | `#attributes=on`                               | Files that `.gitattributes` marks. The one with an unresolved conversation starts open        |
  | `#wide=on`, `#thread-1`, `#merged=unavailable` | Full width, a linked thread, a merged diff that was never recorded                            |

  Not drawn: the signed-out view. Expanded hunks hold placeholder text.

- **Mock only on pull request pages.** The four pages share posted comments and drafts until "Reset" or the browser tab
  closes. Commits and Files changed repeat the state last seen on `pr.html`; opened first, they show three blockers. The
  Stack menus on Files, Commits and Checks load `pr.html`, where the app stays on the tab. Members other than #341 have
  a short description and no comments.
- **Resolving a conflict.** `pr_conflicts.html#mode=restack` is the restack editor: `&step=1|2|review`, `&onto=stack`
  (the base is the branch below), `&plan=empty` and `&plan=auto` with `step=review`, `&state=stale` and
  `&step=2&state=blocked`. A pull request whose one below also needs a restack has no mock.
- **New pull request.** `pull_new.html` has these hashes:
  - `#nohead` is the page when no branch has commits the base lacks.
  - `#empty` is a head that adds nothing.
  - `#missing` and `#missingbase` are stale links to a deleted branch.
  - `#listfail` and `#loadfail` are a branch listing that failed (inside and in place of the form).
  - `#norepo` is a repository with no branches.
  - `#attributes=on` marks both files, as on `compare.html`. The app takes the marks from `.gitattributes`.
  - `#fork`, `#privatefork` and `#forkmain` take the head from a fork, a private fork and a fork's default branch. They
    show the **Allow edits by maintainers** checkbox, its private-fork note, and the sentence that replaces it.

  Choosing `daisy/scope-badges` as the base adds the Stack card.

- **Other states.**
  - Archived and mirror repo banners.
  - Binary file in `blob`.
  - A Markdown file (`?state=markdown`) and an image (`?state=image`, `?state=svg`, `?state=lfs-image`) in `blob`.
  - Hidden-issue project card.
  - Form validation errors (`Alert` destructive) on every create page but `new_file.html`. There, submit a blank, `.git`
    or slash-ended path, or open `#error`.
  - Inline field errors on `login.html`, `register.html`, `new_repo.html` and `issue_new.html`. Submit a blank field, or
    open `?error=1`. On `login.html` that state is the form-level "Email or password is incorrect." alert.
  - One-time token and backup-code reveals.
- **Small notes and rows.**
  - The pull request merge box's "No merge method … fits" line.
  - The "Your review was requested." subscription note.
  - The Markdown editor's `@` and `#` suggestion list and its restored-draft note.
  - The saved-replies empty message.
  - Folded activity rows on `home.html` and `profile.html`.
- **Requests in flight and failed.** Mocks send no requests, so no button shows the busy spinner (`aria-busy`, from
  `static/htmx-busy.js`) and no failed save shows its error toast. The styles are shared: setting `aria-busy="true"` on
  a mock button draws the real busy state.
- **Filters and navigation.** `discussions.html?paged=1` draws the pager a list past 25 discussions gets. `?category=`
  on discussions, organization people and repository tabs, and the profile README call to action. The command palette is
  mocked in `shell.js` (⌘K, `/` or the header button), with sample data for its server modes. Typing finds settings
  sections too, by name or by another word for them (`2fa`, `members`). So is the `?` shortcuts dialog with its
  `g i`/`g p`/`g n` and `j`/`k` keys.
- **Discovery.** `forgot_password.html?nosmtp=1` draws the reset page of an instance that can't send email. The page
  names the administrators, or shows the recovery contact button when one is set. `admin_settings.html?state=nocontact`
  and `admin_users.html?state=nocontact` draw the warning shown while email is off and no contact is set. `/setup`'s
  optional recovery contact field has no mock. Explore with no match ("No public repositories match your filters.") has
  no mock. Neither does the default branch of a repository with no commits, which stays a text box because the first
  push creates the branch.
- **Other workflows.** Pull-mirror settings, a pending transfer, home load warnings, and PR diff error states.
- **Too large to show.**
  - The line in place of the diff on a commit, a pull request, the compare page and New pull request.
  - The line in place of one file's changes.
  - The merge box that says to merge with git.
  - The note under the file finder when it searches only the first files.
- **Admin mode.** `admin_mode.html` draws the page in both states (add `?admin_mode=1` for the running one). Any mock
  with `?admin_mode=1` or `data-admin-mode` on `#cz-header` shows the "Acting as instance admin" banner and drops "Enter
  admin mode" from the user menu. `forbidden.html` draws the 403 page, with the superadmin hint behind `?admin_hint=1`.
  The identity dialog that "Enter admin mode" opens is drawn with its password factor only (type `wrong` for the inline
  refusal, or open `?identity_error=1`). `?identity_locked=1` opens it locked after too many wrong attempts. It is then
  titled for the lock and offers Sign out and Reset password, with Confirm disabled and the wait and unlock time.
- **Without JavaScript.** Any mock with `?nojs=1` applies the app's no-script stylesheet, which hides controls marked
  `js-only`. Those are palette openers, the theme toggle, the Markdown toolbar and Preview tab, the hint about images,
  Copy buttons and Go to file. The header shows its Search link and labelled Sign out. The page's own scripts still run.
- **Confirming in the identity dialog.** `settings.html`, `org_settings.html`, `account_settings.html` and
  `admin_user.html` load `identity-dialog.js`, which draws the same dialog for every form marked
  `data-confirm-identity`. It asks for the password only, plus a two-factor code on `admin_user.html` and once 2FA is on
  in `account_settings.html`. Any password but `wrong` confirms; `wrong` shows the refusal inside the dialog, and
  `?identity_error=1` opens it that way (`?identity_locked=1` opens it locked). Not drawn: the provider and emailed-code
  factors, and the password change, OAuth consent and device approval pages, which keep their fields inline.
- **Admin.** The SSO success and error banners, and users and audit-log pages beyond the first.

## Controls that are mocked or not wired

Server-side actions are faked in the browser:

- removing a collaborator, label, rule, webhook, deploy key or org member;
- revoking a key, and webhook deliveries;
- archive and unarchive;
- changing or deleting a repository (typed-name dialogs that accept any password);
- leaving an org, deleting a comment, and accepting or declining a transfer;
- create and delete branch or tag;
- Watch and Star toggles.

They use the real confirm dialogs, toasts and empty states.

Some controls and forms have no behaviour. In particular:

- **Add forms and saves** in `settings.html`, `org_settings.html`, and `account_settings.html` (Add key, label, rule and
  webhook, Save changes, member Role selects, and Save profile). These do not persist changes. Several forms suppress
  submission without feedback.
- **Code pages** share `code-nav.js`: `?path=` picks the folder in `tree.html` or the file in `blob.html` and
  `blame.html`. Every file but `router.go` and `access-control.md` holds a short sample.
- **File deletion** in `blob.html`: confirmation shows feedback but leaves the file displayed.
- **Mock-only state:** `?repo=private` on any repository page shows the header of a private repository.
- **Mock-only state:** `repo.html?outsider=ada` shows the header on a repository whose owner the viewer has no role
  with. The account menu then starts with a row for that owner. Only the header and the title name them.
- **Mock-only state:** `repo.html?state=empty` draws a repository with no commits as a writer sees it. It has the clone
  URL with an HTTPS/SSH switch, push commands and "Create your first file". `home.html?state=new` draws the Get started
  steps of an account with no repositories, and `home.html?state=signed-out` the public list a visitor sees.
- **Mock-only state:** `home.html?state=quiet` draws Overview with nothing waiting. `#pulls`, `#issues` and `#mentions`
  open its other tabs.
- **Mock-only state:** `repo.html?fork=1` draws the strip under the header of a fork that is 2 commits ahead of and 3
  behind its parent. It has the "Sync fork" button a writer sees.
- **Mock-only state:** `settings.html` draws three push mirrors at once, which a real repository shows one at a time per
  mirror. The three are up to date, failing with an error, and succeeded with a "2 refs diverged" note. The Add dialog
  and each row's Edit dialog open, but saving does nothing. The card's disabled state (`mirror.enabled` off: a notice,
  no Add or Sync now) and the 10-mirror cap line have no mock.
- **Mock-only state:** `settings.html?navigation=locked` shows the Code navigation switch of a repository while the
  instance has it off. `admin_settings.html?navigation=locked` shows the instance's switch while the server's
  configuration has it off.
- **Mock-only state:** `settings.html?state=tag-rule` opens the dialog that edits a tag rule. Every Edit there shows the
  same rule.
- **Mock-only state:** `settings.html?json=branches-choose` opens the import dialog of Branch protection, and
  `?json=repo-choose` the one of the Settings file card. In place of `-choose`, `-preview` draws the list of changes,
  and `-stale` the same list after somebody changed a setting in between. `-same` draws a file that changes nothing, and
  `-error` a refused file. Tick "Remove" in the list to see what a removal costs. Any file you pick shows the same
  sample preview. Export downloads a sample file.
- **Mock-only state:** `admin_mirrors.html?state=off` draws the list with `mirror.enabled` off (the warning, no next
  sync); `?state=empty` draws an instance with no mirrors.
- **List rows.** `pulls.html`, `issues.html`, `discussions.html`, `actions.html`, `milestones.html` and `project.html`
  line their facts up in columns from `lg`, as the account tabs do. Below `lg` they fold them under the title. A pull
  request row has one status, the first thing that stops the merge: "Conflicts" on #338, though its review is also
  missing. "N unresolved" sits in the meta line (#341 and #338 in `pulls.html`; #341 and #319 in `my_pulls.html`).
  `search.html` keeps the stacked rows. A viewer who can't write sees the headings without the checkbox, as
  `issues_filtered.html` draws them.
- **Mock-only state:** `organizations.html?state=empty` draws the page for someone in no organization. `?repos=few`
  draws an organization with no repositories (an owner gets New repository) and one with a single repository.
- **Mock-only state:** `pulls.html?empty=open` empties the Open tab of a repository whose pull requests are in other
  states. It names them: "Also here: 1 draft, 2 merged, 1 closed". `milestones.html?empty=open` and `?empty=closed` draw
  each tab's empty message (`#closed` opens the Closed tab). `repo_transfers.html` ends with its empty state once every
  offer is accepted or declined.
- **Mock-only state:** three pages apply a search from the address on load.
  - `my_pulls.html#q=is:ready+ci:passing` has Status and Checks menus, and branch and review state on rows. `is:ready`
    reads "Ready for review" in its chip. Its heading says blocked rows can't merge yet, and there is no Open badge per
    row.
  - `notifications.html#q=is:saved` or `#q=reason:review_requested` applies one to the inbox (search bar, Reason and
    Repository menus, Save star and Saved view). `#q=zzzz` is a search with no hits: "0/14" tab counts and the empty
    state's Clear filters.
  - `project_board.html#q=label:ui` filters the board in the browser (also `assignee:`, `no:assignee`, `type:`).
    `#q=label:bug+label:bgu` adds a label no card has, listed ticked at the top of the Label menu.
- **Mock-only state:** `?may=approved`, `?may=anon` and `?may=banned` draw a page for someone the Contributions settings
  refuse (`contribution.js`):
  - the line in place of the button in `pulls.html`, `issues.html` and `discussions.html`;
  - the refused form in `pull_new.html`, `issue_new.html` and `discussion_new.html`;
  - the box in place of the comment form in `issue_detail.html`, `discussion_detail.html` and
    `pr.html#tab=conversation`.

  The **+** menu then loses its repository group. `compare.html#viewer=reader`, `#viewer=visitor` and `#viewer=banned`
  do the same there. `pr.html?may=author` tells the team that the author is banned. The settings themselves are
  `settings.html#contributions` (`repo_settings_contributions.templ`). Banning `daisy`, `rchen` or `priya` there, or
  adding `mallory` in `settings.html#collaborators`, opens the dialog that asks about the role or the ban.

- **Mock-only state:** `?deletion=author`, `asked`, `declined`, `waiting` or `reader` on `issue_detail.html`, `pr.html`
  and `discussion_detail.html` picks who looks and where a request stands (an administrator by default; `deletion.js`).
  `&dialog=delete`, `request` or `decline` opens the dialog, and `&typed=wrong` shows a wrong number.
  `pr.html?dialog=delete&pull=stacked` or `merged` shows its warnings. `issues.html?selected=1&dialog=delete` and the
  same on `pulls.html` open the dialog for several. `deleted.html` is the page left at the old address: `?as=admin` or
  `?as=private` for an administrator, `?kind=pull%20request` or `?kind=discussion`. The setting and the waiting requests
  are in `settings.html#contributions`.
- **Mock-only state:** `issues.html?selected=1`, `issues_closed.html?selected=1` and `pulls.html?selected=1` open with
  the first two rows ticked, which shows the bulk selection bar. The bar has Close or Reopen, then Label, Assignee and
  Milestone menus, and Delete. The first row has labels `bug` and `db` and assignee `daisy`, the second only `db`, so
  the menus show all, some and none. In the real app the checkboxes and the bar are drawn only for a viewer who can
  write to the repository. A menu item in the mock only flips its tick; nothing is saved.
- **Mock-only state:** `audit_log.html` filters its sample rows in the page. Pick an action that no sample row has, or a
  day range outside them, to see the filtered empty state with "Clear filters". The date fields open the browser's
  native picker where the app has the calendar field, and the sample has 11 rows, not 126.
- **Mock-only state:** `admin_users.html?dialog=invite` and `?dialog=newuser` open the Create invite link and Create
  account dialogs. `&state=link` shows the link (the invite's for neo@example.test, joining acme-corp as Owner), and
  `?dialog=invite&state=orgerror` the error for an unknown organization. The dialogs ask for the password first and show
  a sample link. `stars.html` pages 10 rows at a time, so its six stars show no pager.
- **Mock-only state:** `admin_repositories.html` and `admin_organizations.html` open outside admin mode; `?admin_mode=1`
  draws the banner and every row's actions. The filter form works on the sample rows (`?state=deleted` shows the Restore
  row, `?owners=none` the organization whose only owner is suspended), and sorting does nothing. `?dialog=` with
  `admin-transfer-repo`, `admin-archive-repo`, `admin-delete-repo`, `admin-org-owner` or `admin-delete-org` opens that
  dialog for the first row that has it. Nothing is saved.
- **Mock-only state:** `profile.html?state=other` draws another user's profile, with Follow in place of Share and no
  Settings tab. `?tab=followers` and `?tab=following` draw the two lists the header's counts link to (they have no tab).
  `&empty=1` draws them empty.
- **Mock-only state:** `invite.html?state=invalid` draws the dead invitation with the recovery contact box. The box is
  `contact-box.js`, shared by the pages below and `forgot_password.html`. `&contact=none` draws it with no published
  contact. `reset_password.html`, `verify_email.html` and `signup_complete.html` draw the shared dead-link layout with
  `?state=invalid` (and `?state=expired` for the first two). `&nosmtp=1` draws each for an instance that can't send
  email, with the "Ask an administrator" contact box (or, on sign-up, Create account). `verify_email.html` adds
  `&signed_in=1` for the version that offers Send a new link. With `&nosmtp=1`, `&signed_in=1&admin=1` draws it for a
  superadmin, who verifies from the admin settings. `forgot_password.html?nosmtp=1&contact=none` draws the no-contact
  box.
- **Mock-only state:** `issue_new.html?chooser=1` shows the template chooser, each template's `about` under its name.
  `?template=bug_report` fills the form from that template's front matter (title, the `bug` label, an assignee) and
  body. Switching template after an edit asks with the browser's prompt, where the app uses its confirm dialog.
  `?chooser=1&config=1` draws the chooser for a repository whose `ISSUE_TEMPLATE/config.yml` turns blank issues off and
  lists contact links.
- **Mock-only state:** `milestone_detail.html?complete=1` draws an open milestone whose issues and pull requests are all
  closed. It has the All done callout with Close milestone, and each tab opens on Closed. `?edit=1` opens the title and
  description editors, where the list's Edit action lands.
- **Mock-only state:** `issue_detail_closed.html?reason=not_planned` draws an issue closed by hand as not planned (the
  Closed · not planned badge and the timeline event). `issues_closed.html` shows one row closed as not planned.
  `?visibility=private` on `issue_detail.html` and `issue_detail_closed.html` draws the Private badge.
- **Mock-only state:** `discussions.html?q=tracing+sort:comments` draws a search with its chip and result count, and
  `?q=zzz` the no-match state. `discussion_detail.html?size=many` has more participants than one row holds.
  `discussion_detail.html` draws replies as threads, with the inline Reply form; `?reply_to=2` opens the form for that
  reply, as the page does without Alpine.
- **Mock-only state:** `account_settings.html?smtp=off` shows the Email section with no outgoing email (no Add email
  button, the note instead).
- **Mock-only state:** passkeys. `account_settings.html?passkeys=none|continue|full|moved|ldap|host|off` draws the
  Passkeys row. The states are an account with none, one with 20 (`full`), a prompt closed early (`continue`), one made
  for an old hostname, an LDAP account, the page opened at another address, and an unusable `server.base_url`.
  `admin_settings.html?passkeys=http|moved` draws the matching warnings, `login.html?passkey=failed|sso|host` the
  refusals, `totp_verify.html?passkey=1` (`&locked=1`) and `reset_password.html?passkey=1` the passkey button. The
  browser's own prompt can't be mocked: the buttons go straight on.
- **Mock-only state:** `account_settings.html?signing=empty` shows the Signing keys section with no keys.
  `?signing=removed` opens the "Removed keys" disclosure. Remove, Revoke and Restore move a key between the lists and
  the disclosure in the browser only (Restore asks for a password but accepts any). The Add signing key dialog switches
  GPG and SSH but stores nothing.
- **Mock-only state:** `settings.html?rename=error` shows the Rename form refused because the name is taken. The mock
  checks names against a short built-in list and renames nothing on the server.
- **Mock-only state:** `org_settings.html?rename=error` shows the Organization name Rename form refused because the name
  is taken. The mock checks names against a short built-in list and renames nothing on the server.
- **Mock-only state:** `account_settings.html?rename=error` and `admin_user.html?rename=error` show the Username form
  refused because the name is taken, and `account_settings.html?names=none` an account that was never renamed.
  `username-card.js` draws the form and the former names on those pages and on `admin_users.html`; nothing is saved.
- **Mock-only state:** `account_settings.html?export=requested|ready|failed` shows each row of "Export your data";
  Request export moves the default row to requested. The real page shows the row the user's latest export is in.
- **Mock-only state:** `org_profile.html?tab=teams` shows the Teams tab, which only members get; the real page falls
  back to Overview for anyone else. `?tab=people` shows the People tab as an owner sees it, and `&viewer=member` as a
  plain member does (roles as text, no Invite or Remove). `&q=` and `&role=` filter its eight sample rows in the page,
  and a query matching none draws the empty state. `?viewer=outsider` drops what only members get: People, Teams and
  Settings. `?tab=repositories` and `?tab=packages` draw those tabs, and `org_settings.html` and `account_settings.html`
  sit under the same header and tabs. `czOwnerHead()` in `shell.js` draws that header for all five pages; location,
  email, followers and the other facts are in the side panel on Overview only.
- **Mock-only state:** `org_profile.html?tab=teams&teams=none` shows the Teams empty state.
  `org_profile.html?tab=teams&team=platform` opens a team inside the tab (`&team=docs` and `&team=design` too), whose
  side panel shows one section at a time. `&viewer=member` on it draws the read-only page a member who is not an owner
  gets (no Settings tab, no Repositories section: grants name private repositories).
- **Mock-only state:** `org_profile.html?state=empty` shows the overview of an organization with nothing public (an
  owner gets New repository). `org_profile.html?tab=teams&team=platform&repos=none` shows the Repositories section when
  no repository is left to add. Removing every token in `account_settings.html` shows the token empty state.
- **Mock-only state:** `new_file.html#preview` fills a sample file and opens Preview changes. In `gist_new.html` and
  `gist_edit.html`, type a `.md` filename to get the Markdown tools back.
- **Push rules on a commit.** The three file pages show the message pattern under the commit message, which the app does
  only when the repository has one. `edit_file.html` has a Protected path state: no Commit to, and Commit changes is
  disabled. Its Edit by a maintainer state, `new_file.html#maintainer` and `upload_file.html#maintainer` are a fork's
  file pages, opened by somebody whom only edits by maintainers let in. `pr.html#merge=push-rules` is the merge box of a
  fork's pull request that a push rule refuses.
- **Mock-only state:** `commits.html#q=author:daisy+since:2026-05-09` filters the sample rows in the browser (any
  `author:`, `since:`, `until:`, `merges:only|hide` and text, with the bad-token notice for `since:march`).
  `#state=empty` and `#state=truncated` draw two states the app reaches only with a filtered search. In the first the
  search matches nothing, and in the second it stops at the 10,000-commit cap. The app submits each popover as a GET and
  renders the result on the server.
- **Mock-only state:** `refs.html#tags` opens the Tags tab, which the app serves at `/refs/tags`. `v0.1.0` has no
  Delete, as for a tag whose rule refuses the viewer. `refs.html#q=dependabot` searches the branches and
  `refs.html#tags&q=rc` the tags; the data holds a capped `2,000+` row and a "No shared history" row. The real page says
  "No shared history" only when both histories fit within the 2,000-commit cap.
- **Mock-only state:** `upload_file.html#many|one|error` fills the list with sample files (several, or one) or shows a
  refused batch. The app reaches the list by choosing or dropping files, and the refusal only from a submit the server
  turns down. Its client checks catch a duplicate or an over-limit file before sending.
- **Mock-only state:** `release_detail.html#draft` is the page of a saved draft, with Publish release and its dialog.
- **Mock-only state:** `gist_detail.html?owner=daisy` is another person's gist, as the rows of `gists.html` open it.
- **Diffs outside a pull request.** `diff-page.js` draws the diff of `commit.html` and `compare.html` with the toolbar,
  file panel and cards of the Files tab, and that of `pull_new.html` without toolbar and panel. The expanders work, also
  next to hidden whitespace. In the app the server renders it all, and each expander asks for its lines.

  | Hash                                      | Draws                                                                              |
  | ----------------------------------------- | ---------------------------------------------------------------------------------- |
  | `#view=unified`, `#single=on`, `#wide=on` | Another layout than the default, which is split with every file                    |
  | `#viewed=1`, `#viewed=changed`            | The first file viewed; on `compare.html` also the second one changed since         |
  | `#expanded=1`, `#ws=hide`                 | Every line of the first file; lines that differ only in space hidden               |
  | `#panel=tree`, `#menu=view`               | The file tree; the View menu open                                                  |
  | `commit.html#files=many`                  | 57 more files of every kind, which bring "Find a file" (the app shows it past ten) |
  | `commit.html#menu=open`                   | The Download menu (`.patch` and `.diff`), whose links go nowhere                   |

  `#attributes=on` marks two files as Generated and Diff off on all three pages. `commit.html#note=on` adds the card of
  a Git note.

  `commit.html#checks=open` opens the list of checks, and `#checks=none` is a commit without any.
  `commit.html#body=long` is a description cut to five lines. `compare.html#commits=open` opens the list of commits.

  `package-lock.json` stands for a file over 400 changed lines, collapsed by default, with a 12-line sample body.

- **Revert and cherry-pick.** `commit-actions.js` draws the dialog on `commit.html` and on a merged `pr.html`. The app
  shows the buttons to writers only. **Mock-only state:** `commit.html?apply=revert|pick|merge|private|conflict|empty`
  opens it, and so does `pr.html?apply=revert|conflict|empty#pr=merged`.

- **Mock-only state:** `owner_packages.html?state=list|manage|delete|relink` shows the tab to anyone but the path owner,
  to the path owner, and the two dialogs. The path owner sees Delete and Re-link per row, and a package in a private
  repository they cannot read, named but not linked. Delete and Re-link only toast. The organization bar's Packages tab
  and `org_profile.html` link to this page, which stands for an organization too. `account_settings.html` and
  `org_settings.html` show the package line with a quota; the real pages show usage alone when the quota is `0`.
- **Mock-only state:** `unsubscribe.html?link=thread|all|invalid` shows the confirm page for a thread link, for an
  all-email link, and for an invalid or expired link. `search.html?state=error` shows a failed query, with the issues
  group missing, and `search.html?q=oauth&type=bogus` shows the notice that names an unknown type and lists the valid
  ones.
- **Mock-only state:** `admin_access_policies.html?state=on|off|confirm` shows the allowlist with rules, with none, and
  with the confirm dialog open.
- **Mock-only state:** `sso_settings.html?scim=off|new|token|on|warn` shows the SCIM card off, on with no request yet,
  with a token just created, with conflicts, and on while SAML is off. Without `scim` SAML was never set up, so SCIM
  can't be turned on. `?link=verified|unverified|superadmin` opens the Link dialog, two accounts at once when separated
  by a comma, and `?groups=off|saml|scim` picks where groups come from. `admin_user.html?u=rchen` is a provisioned
  account and `?u=lena` one SCIM suspended.
- **Mock-only state:** `package_detail.html?state=container|private|generic|delete|mismatch|relink|quota` shows a
  container package, one in a private repository, and a generic package. The other states are the Delete tag dialog, a
  package after a transfer, the Re-link dialog, and the quota-reached notice.
  `repo_packages.html?state=list|publish|empty` shows the list, the open publish panel, and no packages.
- **Mock-only state:** `repo_import.html?id=1&state=` shows the status page as
  `queued|copying|running|waiting|paused|private|cancelled|done|report|failed|warning`; without `state` it plays an
  import of the code alone. `repo_import.html?more=1` opens the form with every option ticked and a private host.
  `&source=github|gitlab` opens it with the token steps of that site, which are those for packages. `?sync=1` opens it
  with the repository kept in sync. `my_repositories.html?imports=running|ended|mixed` shows the Imports button.
  `repo.html?import=running|paused|reader|done` shows the "Still importing" banner, `reader` without its link and `done`
  only the link in About. These pages have author states: `issue_detail.html`, `pr.html`, `issues.html`, `pulls.html`,
  `discussions.html`, `discussion_detail.html`, `releases.html` and `release_detail.html`. The states show an outside
  author, one offered to the viewer (`?author=offered`) and one the viewer has claimed. In the last two states `pr.html`
  opens as `#viewer=author`, without Review changes. All of these are in the page's Mock state button.
- **Mock-only state:** `release_new.html` and `release_detail.html` switch their Assets card with `?state=`:
  `queued|uploading|partial` on the new release, `empty|uploading|error` on a saved one.
- **Team grants:** the Repositories section of the opened team in `org_profile.html` changes and removes rows in the
  page only. The Collaborators card in `settings.html` shows two read-only "via team" rows, which the real page lists
  only for an organization repository.
- **Links to a page with no mock:** any link to a page in the table above.
- **Auth states:** the sign-in error banner, the email-first signup flow, and expired and invalid reset or verify links.
  Also the Sign-in page with Forgot password? absent (it is always shown now).

## Deliberate differences from the real app

- **Badge colours.** `badges.html` lists what each colour means and has no route. Green is good, purple finished, red
  failed or blocking, and amber worth a look. Solid blue is changed since you looked, solid black or white new, grey
  quiet, and an outline a fact. Every mock follows it.
- **Buttons.** `buttons.html` says which button to use and has no route. Solid is for the one main action of an area,
  white with an edge for the rest, and plain for small tools. A red edge is to ask, solid red to delete, and green for
  merging only. Every mock follows it.
- **Sidebars.** `sidebars.html` lists the four cards a sidebar is built from and has no route: titled, grouped, buttons
  and navigation. Every mock and every page of the app follows it.
- **Projects list progress.** `project.html` writes "2 of 8 in Done" as fixed text. The real page counts the cards in
  the board's last column against all its cards and names that column. So a board whose last column is "Shipped" reads
  "N of M in Shipped". The bar is hidden for a board with no cards.
- **Project board cards.** Every card opens the card dialog, with the linked issue or PR shown as a link inside it. In
  the real app only note cards open the dialog; a linked issue or PR card navigates straight to that item. Its project
  menu edits, closes and deletes in the page only, and the card dialog's footer never shows "Saving…" or a failed save.
- **CI mocks.** `actions.html`, `actions_run.html`, `actions_environments.html`, `actions_environment.html`,
  `pr_checks.html` and `repo_settings_ci.html` carry a dashed "Mock state" bar (or `?state=` and
  `?role=reader|writer|admin`). It switches states and the viewer's role in the page. The real pages derive both from
  the data and the session, and have no such bar. The deployment states of `actions_run.html` fix who may decide:
  Approve goes to the wait timer state, Reject shows a toast.
- **Actions and called workflows.** Four states of `actions_run.html` show them. They are a Run with a called Workflow,
  one that fetches, one whose sources could not be loaded, and a Job whose source was withdrawn. The real page reloads
  by itself when the fetch ends, and the mock stays.
- **Log viewer.** `actions_run.html` draws the log bar, per-line times and line ranges over its short sample logs. The
  "Showing lines 1–5,000 of 41,230" window note appears in the Log truncated state only. Search counts the marks on the
  page, where the real page asks the server for the whole log. "Copy link" shows a toast instead of using the clipboard.
  The mock has no Load earlier lines (it appears once a window starts past line 1) and no Step outside the loaded
  window.
- **Repository runners.** `settings.html` carries the Runners section. `repo_settings_ci.html` draws it inside the full
  CI/CD page, as the real settings page now does, with the enable toggle and secrets above it.
- **Caches card.** `repo_settings_ci.html` lists five caches. The real page lists the 50 most recently used and adds
  "Showing the 50 most recently used of 123" past that. Caching off still lists caches saved before it was turned off.
- **Organization CI/CD.** `org_settings.html` carries the secrets and runners cards of an owner's page with no mock
  state for CI off or no secret key. The real page hides the section while `ci.enabled` is off. `repo_settings_ci.html`
  always lists inherited organization secrets, where the real page lists them only when the owning organization has any.
- **Run page timestamps.** The log stores no per-line times, so the Timestamps toggle shows when each Step started, in
  its header. The mock shows the same. Line numbers run through the whole Job, so `#L42` is one anchor per Job.
- **Repository settings webhooks.** `settings.html` always shows "An organization webhook also fires for this
  repository". The real page renders it only when the owning organization has a webhook, and never for a personal repo.
