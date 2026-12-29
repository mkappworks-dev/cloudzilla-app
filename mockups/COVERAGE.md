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
header and the file tree. `commits.html`, `tree.html` and `pr.html` carry the icon: a mix of states on the commit list,
success on the tree's last-commit row, `pr.html#ci=` under the title, in words ("CI passed"). `pr_checks.html` draws one
Run card per Run with its Jobs, then an "Other statuses" card for external CI.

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

- **Empty states.** Issue and PR lists with no match ("No open issues match these filters."); a repo with no commits as
  a reader sees it ("This repository is empty."), empty directory, no releases, no milestones, no projects, no wiki page
  ("This wiki has no Home page yet."), empty discussion and PR lists, no checks (the curl example).
- **Security tab states.** `security_secrets.html` and `security_secret_alert.html` switch states with `?state=` but not
  the type filter's narrowing, a filtered empty list ("No open alerts of type …"), a second page of alerts, or the alert
  page of a Cloudzilla token (no Allow menu).
- **List notices.** Lines under a list's search field (`ListFilterBar`'s `Notices`): a token such as
  `sort:comments-desc` was searched as text; an unknown key such as `bogus:value` was searched as text, shown only when
  nothing matched; a page past the end (`?page=2` on a one-page list) shows the last page and says so.
- **Sign-in without Google.** `login.html` and `register.html` draw "Continue with Google" and its divider. An instance
  without Google OAuth configured shows neither.
- **Read-only and signed-out views.** No Edit, Delete or Manage controls; "Sign in to reply."; a locked issue the viewer
  cannot comment on; the `pr.html` merge box's lock line ("Only collaborators with write access…") in place of Merge and
  Close.
- **Private branches.** `refs.html` has the New branch switch, the Invite list (a sleeping invite included), Make
  private and Make visible; `pr.html#vis=private` the badge, "Visible to", the publishing merge and, with `&pr=merged`,
  Reveal. `pulls.html` and `actions.html` have one private row each, `notifications.html` an invite, and `settings.html`
  the notes on webhooks and push mirrors. Not drawn: making a branch private that a mirror already copied, and a merge
  that waits for a code owner who isn't invited.
- **Code navigation.** A click on a name in `blob.html`, `blame.html`, `commit.html`, `compare.html` and `pr_files.html`
  opens the symbol box, and `s` or Find symbol the name field.
  `?symbols=results|several|definition|loading|reading|large|busy|own-busy|none|limited|error` opens one state of the
  box. The field also suggests names from the repository, and `repo.html` and `tree.html` have it too:
  `?symbols=find|find-results|find-words|find-reading|find-large|find-busy|find-none|find-limited|find-error`. Its
  repository is a fixed list of about twenty names, so typing `pars`, `pCF`, `conf` or `get` finds something. A few
  names have real sample results (`PageBlob`, `New`, `Get`, `RequireScope`, `Scopes`); every other name shows one sample
  use. Opening a result marks its line and the name in it.
- **Page width.** From 1500px a button in the header of `blob.html` lets the page use the whole window. `?wide=1`.
- **File outline.** `blob.html` lists the open file's names, or a Markdown file's headings, from Outline or `o`: a
  column from 1280px, a box from 1024px and a sheet below. `code_service.go` has the long sample.
  `?outline=open|filter|loading|partly|cut|none|large|skipped|busy|limited|error` opens one state.
- **PR states.** `pr.html` opens on the middle pull request of a Stack. Its Mock state button changes the state, the
  viewer, the merge box and the rest, shows only the options that apply, and stays open so they can be combined;
  `pr_files.html` has one too. The same states open through hashes, which the button keeps in the address:
  `#pr=open|draft|merged|closed`,
  `#merge=ready|needs|rules|checks-pending|failing|changes|conflicts|auto|stack|stack-blocked|stack-behind|stack-restack`,
  `#viewer=reviewer|author|readonly`, `#ci=success|failure|running|none` (the CI label under the title, and the merge
  box's row of checks that are not required; `none` says no checks are configured), `#branch=delete|restore` (on a
  merged pull request, the state card that offers Delete branch or, once it is deleted, Restore branch with its timeline
  entry; every merged card links the merge commit, readers and fork heads see the text and link only, and `#pr=closed`
  ends with a card that offers Reopen to a writer), `#manage=yes` (a repo admin or owner, who gets Dismiss review on a
  blocking request for changes), `#head=fork|hidden` (a pull request from another repository's branch, named
  `owner/name:branch` or, for a private fork the viewer can't read, "a fork"; it drops the check-out menu and swaps
  Update branch for a note; join with `&`). `#merge=conflicts` lists 3 of 13 conflicting files, and
  `#pr=draft&merge=conflicts` keeps the same resolve steps. `rules` is a merge held by branch protection rules beyond
  reviews and checks (open conversations, an unverified commit, a missing code owner approval), each its own row and
  entry in the header. The `conflicts` box carries the command-line steps in three numbered steps: merge, fix, then a
  `git add` naming every conflicting file, `ready` offers Update branch, and `viewer=readonly` on `ready` reads "Ready,
  waiting for a maintainer". A dismissed review's timeline entry ("Dismissed by …: reason") has no mock.
  `pr_files.html#merged=unavailable` is a merged PR whose diff was never recorded ("Diff unavailable after merge."); the
  Commits tab says the same for its commits and has no mock.
- **Review threads.** `pr_files.html` draws an open thread (a comment with a suggestion, a reply, Reply and Resolve) and
  a resolved one collapsed to a line with Show. Resolve, Unresolve, Show, Reply, Reply and resolve, deleting a comment
  and starting a thread with "+" all work and keep the file list's unresolved count and the summary's "N unresolved" in
  step. Each comment has a "⋯" menu (Edit for the author's own comments, Quote reply, Copy link, Delete comment… behind
  a confirm dialog), and the "+" shows on hover, focus or a tap on the line number in every row, deleted ones included.
  Dragging from "+" or a line number, or Shift-clicking a second "+", comments on several lines through the app's
  `static/diff-line-ranges.js`. Switching to Split moves the threads and open forms into the split table with the app's
  `static/diff-threads.js`. An Outdated thread (its line was changed or removed) renders collapsed above its file's
  first hunk with an "Outdated" pill and its line, in `docs/api-reference.md`; Show expands it, and it isn't counted in
  the demo's unresolved total. A thread whose line is in no hunk looks the same without the pill, and one on a file no
  longer in the diff sits above the first file.
- **Overview and Conversation tabs.** Every pull request mock has five tabs, and `pr.html` draws the first two:
  `#tab=overview` (the default) and `#tab=conversation`. Overview runs the description, the merge box (or, on a merged
  or closed pull request, its state card), then Activity: one line per event, newest first, folded to six with "Show N
  older". A comment, a review and a resolved conversation are lines that link to their card in Conversation.
  Conversation holds two groups, Unresolved and Resolved, with one sort menu; its sidebar keeps only what needs a look,
  Reviewers, participants and Unsubscribe. Commits, Checks and Files changed have no sidebar: the tab counts say what is
  new, and the diff needs the width. `#desc=long` folds a long description behind "Show full description".
- **What needs a look.** The sidebar opens with a card of links, which stays out of the folded Details below `lg`. From
  `lg` up it stays in view while the rest of the page scrolls. Its first row says how many comments are new to the
  viewer and counts what is unresolved; it leads to Conversation, and there it opens the new ones. Its second is about
  the reviewer's own review: `#review=changed` (the default) says "1 changed file" and leads to it, `current` says the
  review is up to date, `none` that there is none yet; Review changes sits under it, and submitting the dialog moves it
  to `current`. `#pending=yes` adds the pending comments and turns the button into Finish review. A read-only viewer
  never sees the review rows, and an author only the pending one. While it is `changed`, the Files changed tab shows "1
  changed" on every pull request page, and `pr_files.html` (same `#review`) offers those files as a filter. The row
  links to `pr_files.html#show=changed`, which shows only what is new in them.
- **Pull request details.** Every section is a card on the page background, so its outlined buttons stand out. Below the
  first come Reviewers, then one card divided into groups, each value under its name (Assignees, Labels, Milestone,
  Linked issues, Participants), then the Unsubscribe and Convert to draft buttons. Long lists fold: four reviewers
  (changes requested first, then waiting, then approved), three assignees, five labels, three linked issues and six
  participants show, the rest behind "Show N more" or a "+N" chip, and a single extra one is never folded. A stacked
  pull request has a Stack card between the first card and Reviewers, which always shows this pull request and its
  neighbours, highlights this one, and folds the rest. `#size=many` fills every list, with `&merge=stack` for a Stack of
  nine.
- **Conflict steps.** With conflicts the merge box lists the files and folds the git commands behind "Resolve on your
  machine". They start open for `#head=fork|hidden` and `#viewer=readonly`, which have no Resolve conflicts button.
- **Met requirements.** Every merge box folds the rows that pass into one "N requirements met" line ("All N" when
  nothing blocks), and keeps blockers and notes in view.
- **What holds the merge back.** The merge box header says what has to happen next and the rows give the detail. A row
  links to where it is fixed: the required checks row to Checks, with each failing or running check named under it,
  unresolved conversations to the first one, an unverified commit to that commit. "Enable auto-merge" is outlined, since
  only merging is green. Once it is on (`#merge=auto`) the header names what it waits for and who turned it on.
  Conflicts list three files, the rest behind "Show 10 more files". On a phone the footer buttons stack at full width.
- **Unresolved conversations.** The Unresolved group of the Conversation tab lists every general comment and review
  summary, then conversations on code; each one stays there until someone resolves it. Files changed is the home of a
  conversation on code, so it is a row here too. Every card starts collapsed to its name or file and line, its tags
  (Suggested change, Outdated, Changes requested, Reopened), and two lines of its first comment, with the number of
  replies and the date of the last one at the right (at the bottom on phones); no replies shows no count. It opens in
  place, where the count and date give way to the comments; only following a link to a card opens it for you. "Expand
  all" opens every one. An open code card names the file and line, links to it with View in files, which a collapsed row
  leaves out, and holds the code in its own bordered box with the commented line in blue; the comments follow on the
  card along a thread line, a suggested change in a box of its own. Comment text wraps at about 100 characters however
  wide the card is. Resolving moves a card to Resolved, folded to its opening words and who resolved it, and adds a line
  to Activity.
- **New comments.** Comments by others since the viewer last opened a conversation count as new: the row gets an "N new"
  tag and shows the newest comment's words, and it sorts to the top of Unresolved. Opening the row clears the tag but
  doesn't move it, and marks the new comments inside until they have been on screen for three seconds. "Show new" opens
  only those rows, and the Conversation tab counts what is left on every pull request page. What counts as new follows
  `#viewer`.
- **Comment replies.** Every comment has a Reply bar, one level deep. Only conversations on code count towards the merge
  box and its branch protection row. Every comment and reply has a "⋯" menu: Edit on your own, Quote reply, Copy link,
  and Delete comment… for `#viewer=reviewer|author`. Reply, Quote reply and Edit open the full comment box (Write,
  Preview, toolbar), and Reply and resolve does both at once. Deleting a comment that has replies leaves "This comment
  was deleted." above them; deleting the only one removes its card, and the dialog says so. A review summary takes
  replies and can be resolved like any comment, but can't be deleted.
- **Finding comments on the code.** The side panel of `pr_files.html` has two tabs. Files marks a file with a comment
  icon and count, dark while a conversation is unresolved, grey once none is, and a folded folder in the tree view adds
  up its files. Comments lists every conversation by file with its line, state, opening words and replies, and a click
  jumps to it. "N unresolved", next to Review changes, is a button that goes to the next open one; with two or more,
  arrows beside it step both ways and it reads "2 of 5 unresolved" ("2 of 5" on phones). `pr_files.html#unresolved=5`
  has five, the default two. Conversations stay between the lines, at a readable width; a round marker beside the line
  number, holding the comment count, folds one away or brings it back, and "Fold comments" (in View on phones) does it
  for all of them. A folded one leaves a button in place of its line number, solid with an icon and its comment count,
  or outlined with a tick once resolved, which opens it as a card over the diff, so the code never moves: beside its
  line from `lg` up, a bottom sheet below. Escape, a click elsewhere or resolving it closes the card and keeps a reply
  draft; "Show in diff" puts it back between the lines. With comments folded, the Comments tab and the arrows open the
  card too. The page opens in Split, Single file and list view, with Previous and Next file under the diff; below `md`
  it shows the unified diff.
- **File list.** The side panel starts level with the diff controls and holds the viewed count, the added and removed
  totals and the files, so no summary line sits above the diff. The list, the default, gives each file two lines: a mark
  for added, modified, deleted or renamed, the name, and its comments; then its folder and line counts. File names are
  medium weight and dark; folders are small grey monospace ending in "/", with a filled folder icon and guide lines in
  the tree, and a line between files in the list. A viewed file is dimmed with a tick, one changed since it was viewed
  has a blue dot, a conflict a red triangle. The tree drops the line counts and puts a folder holding a single folder on
  one row. "N changed since your review" narrows the list, the diff and Previous and Next to those files; it is the only
  sign of them, for one file or hundreds. Past ten files there is a "Find a file" box: `pr_files.html#files=many` has
  128, of which only the first four have a diff. Below `xl` the diff options fold into View.
- **Only what is new.** "N changed since your review" opens `pr_files.html#show=changed`: those files alone, each with
  only the lines that changed since the review. Under it, "Whole files" (`#show=files`) shows their full diffs and "Show
  all" goes back to every file. Below `lg` a line above the diff says so too, since the panel is folded. The panel's
  counts cover the files listed. Removed lines take no comments. `&since=all` draws every case: a file whose changes
  from `main` are left out, one that shows its whole diff because both sides changed the same lines, one only `main`
  changed, and one that is no longer in the pull request.
- **Which changes show.** The menu above the diff of `pr_files.html` offers all changes, those since your review, only
  one commit (`#from=5d2e8c1&to=3b1f7da`) and any range (`#to=3b1f7da` is everything up to a commit). A range that stops
  before the latest commit takes no comments and no Viewed marks. The panel's "since your review" filter is hidden in a
  range, and a range wins over `show` in the address. `#from=5d2e8c1&to=9c8e2a4&since=all` has a file `main` also
  changed and one the commits undid. `#to=0000000` is a commit a force push removed.
- **How the diff looks.** One View menu holds the layout, full width, one file at a time, wrapping, whitespace and
  folded comments. Full width (`#wide=on`, from 1400px) widens the panel and the code, not the header or the toolbar.
- **Issue numbers in text.** A `#N` that exists in the repository is a link in `pr.html` (description),
  `issue_detail.html` and `discussion_detail.html` (a comment, a reply) and `pr_files.html` (a line comment). On the
  real pages a number with nothing behind it stays plain text.
- **Stacks.** `pr.html#merge=stack` is the middle of a three-member Stack: the Stack section first in the sidebar and a
  merge box of two labelled sections, Stack (the numbered rail of the pull requests the merge lands, this one
  highlighted, a muted "stays open" line for the one above) and "Requirements for #341", then "Squash and merge 2"; the
  timeline entries sit under History. `stack-blocked` has a failing check on the one below, `stack-behind` is out of
  date with a Restack button, and `stack-restack` is a restack the server couldn't do, on a pull request whose Stack was
  dissolved. `pulls.html` and `my_pulls.html` draw the "2/3" chip on #341. The Try again button, shown once the conflict
  is gone, leaving a Stack, a rewritten branch below, and a member above the Bottom that conflicts with the base have no
  mock.
- **Switching inside a Stack.** On `pr.html`, choosing another pull request in the Stack card, the header's Stack menu
  or the merge box replaces the page's content without a page load. The row shows a spinner while it loads, the tab
  stays, the page goes to the top with focus on the title, and Back returns. An unsent comment waits on the pull request
  it was typed on. `&pull=340|341|342` opens a member directly (#340 and #341 are open, #342 is a draft; up to 348 with
  `&size=many`). Members other than #341 have a short description, no comments, #341's people and labels, and a merge
  box that doesn't list the Stack. The Stack menus on the Files, Commits and Checks mocks load `pr.html` instead.
- **Resolving a restack conflict.** `pr.html#merge=stack-restack` offers Resolve conflicts; `&restack=local` is a
  conflict the page can't handle, and `#merge=checks-pending&restack=done` shows the timeline entry afterwards.
  `pr_conflicts.html#mode=restack` is the editor, one commit at a time: `&step=1|2|review`, `&onto=stack` (above the
  Bottom, where the base is the branch below), `&plan=empty` (a commit left with no changes) and `&plan=auto` (nothing
  to choose), both with `step=review`, `&state=stale` and `&step=2&state=blocked` (a later commit the page can't
  handle). Continue, Back and Restack branch work. A pull request whose one below also needs a restack has no mock.
- **Ready with notes.** The `#merge=ready` box is behind the base and has unresolved threads, so its header is neutral
  (`bg-muted/40`, title `text-foreground`) while the icon and Merge stay green; the title names the threads and leaves
  the divergence to its row beside Update branch, and that row calls the update optional, except above a conflict, where
  it says that resolving updates the branch. Below `sm` Update branch and Dismiss review sit under their row's text; a
  Ready box with nothing to note stays green and has no mock.
- **Stack and Blocked in the header.** `pull-header.js` draws both as small buttons on a status line under "wants to
  merge": Stack, the CI status, then Blocked. A lone status joins the line above instead; the mocks draw this for CI
  only (`pr.html#merge=ready`), not for a Stack or a blocker without CI. The header keeps its height on every tab.
  "Stack 2 of 3" opens the list of pull requests, on Overview too, where the sidebar also has the Stack card. One
  blocker is named on the button, which links to the merge box or Checks; several read "Blocked: Conflicts with main
  +2", naming one that must be fixed before one that only waits, and open the full list. It is red when something must
  be fixed and plain when only waiting, and a draft with nothing else wrong has none. `#blocked=many` on Commits, Checks
  or Files changed draws several. `pr.html` follows its box, and Commits and Files changed repeat the state last seen
  there; opened first, they show three blockers, and Checks always does.
- **Pull request tabs.** Filled tabs in a box as wide as the tabs. Below `xl` their icons and the added and removed line
  counts go. Below `sm` only the names stay, with "Files" for "Files changed", and the "new" and "changed" badges become
  dots, so all five fit a 390px phone beside the comment button. On anything narrower the row scrolls. The tabs and the
  comment button stick to the top of the screen while the page scrolls.
- **Repository menu on phones.** Below `sm` one button naming the current section replaces the row of repository
  sections on every repository page. It opens a bottom sheet listing all of them with their icons and counts. Without
  scripts the row stays, and scrolls sideways.
- **Add comment.** A button at the end of the tab row, an icon below `xl`, opens the pull request's only new-comment box
  from every tab. From `lg` up the box pops up under the button, or above it when there is no room below; on anything
  smaller it is a bottom sheet. A click outside, Escape or the button closes it and keeps the draft, and the button then
  says "Finish comment" (a dot below `xl`). A comment posted from another tab raises the Conversation count and shows
  "Comment added" with a View link that opens it; on Conversation the page scrolls to it. Mock only: the four pages
  share posted comments and drafts until "Reset" or the browser tab closes.
- **Outdated and changed marks.** Outdated is grey, because the comment is only old. "Changed since you viewed" and its
  dot in the file tree are blue, like the "1 changed" tag.
- **Review changes.** The box opens under the button that was clicked, on Overview and Files changed, and scrolls inside
  when there is little room below; it goes above the button only when that has more. Below `lg` it is a bottom sheet. A
  click outside, Escape, Cancel or the button closes it and keeps what was typed. `popdown.js` places this box and the
  Add comment one.
- **Pending review.** Both new-comment and reply forms offer "Start a review" and "Add single comment"
  (`viewer=readonly` sees "Comment" and "Reply"); the first marks the comment "Pending", and the "Review changes" button
  reads "Finish review" with a count, in `pr_files.html` and, through `#pending=yes`, `pr.html` (open, draft, merged or
  closed). The dialog turns into "Finish your review" with a summary optional for Comment and "Discard pending review…"
  behind a confirm; on a merged pull request only Comment is enabled. The summary hint is a grey note for Comment alone:
  Approve shows none, Request changes shows it only after an empty submit, and that submit turns it red.
  `pr_files.html#pending=3` opens that state with a count and no comments drawn. Another user's view of a pending
  comment is "nothing", so it has no mock.
- **Viewed files.** `pr_files.html` draws the signed-in viewer's marks: each file header has a "Viewed" checkbox after
  "View file →", the file list a "N / M viewed" count, a progress bar, a tick on viewed files and a dot on files changed
  since the viewer ticked them. Of the mock's files, `0042_access_token_scopes.sql` loads viewed and collapsed, and
  `token_store.go` loads changed and expanded with the "Changed since you viewed" pill (a bare warning dot under 640px)
  and an unticked box. Ticking collapses the file and unticking expands it, both keeping the count, bar and list marks
  in step; following a link to a thread inside a collapsed file expands it. The signed-out view shows none of it and has
  no mock.
- **Conflicting files.** On an open pull request with conflicts, `pr_files.html` marks each path both branches changed
  (`auth.go` in the mock, with `#blocked=many` or after `pr.html#merge=conflicts`): a red warning triangle in the file
  list and tree, and a red "Conflict" pill after the path in its file header. A merged or closed pull request, or one
  without conflicts, has no marks.
- **Expanding hunks.** In both layouts of `pr_files.html`, hidden unchanged lines sit behind one expander row per gap in
  place of the hunk header. A gap of 20 or fewer lines has one button reading "6 hidden lines" beside its chevron. A
  longer gap has chevron buttons in the line-number gutter ("Show 20 more lines below", "Show 20 more lines above" as
  aria-labels and tooltips), then a "Show all N lines" button, then the hunk header, all on one line; the row after a
  file's last hunk has no up chevron and the row before the first hunk has no down chevron. A partial click leaves the
  rest of the gap as one row. After an "above" click the row left over drops the hunk header, which would name a start
  line now on screen. The mock fills the revealed rows with placeholder text; the app reads them from the pull request's
  head and answers a moved branch with a toast asking to reload. Below `sm` the hunk header wraps instead of truncating,
  onto a line of its own when it doesn't fit beside the buttons.
- **Files on phones.** Below `sm` `pr_files.html` shows one gutter, the new line numbers (a deleted line's is blank, its
  − and tint carry it), the file list's folded box gives way to a Files button in the toolbar, and Hide whitespace, Wrap
  lines and Single file sit in a View menu as checkboxes kept in step with the wider screens' buttons. Thread cards span
  the diff at every width, and below `sm` they and the suggestion in them lose their borders and side padding, the date
  sits under the author, and Resolve conversation takes its own row under Reply. Wrapped diff lines here and in
  `commit.html` hang under their code, never under the sign, and break after punctuation before splitting a word; Wrap
  lines off scrolls sideways. `pr_files.html#thread-1` is a linked thread, which opens and names its file and line.
- **New pull request.** In `pull_new.html` the base side (repository, branch) and the head side sit in two columns from
  `xl` and stack in one below it; the repositories show only where there is a fork to choose, and long names wrap in the
  pickers. In `compare.html` the pickers stack full width below `sm`. The page opens on the newest branch with commits
  the base lacks; `#nohead` is the page when there is none. `pull_new.html#empty` is the head that adds nothing to the
  base ("… already has everything on this branch"), and `#missing` a stale link to a head branch the repository doesn't
  have: the select lists it as "chore/apply-session (missing)" and is marked invalid, the error under it names the
  branch ("There's no branch … in this repository. Choose another head branch."), and Create pull request and Save as
  draft are off. `#missingbase` is the same for a base branch, with the error under Base and focus on it. `#listfail` is
  a branch listing that failed: the summary says "The branches couldn't be loaded." beside a Retry button (the mock's
  Retry clears the failure), which takes focus, and the same two buttons are off, rather than claiming a branch is
  missing. Each message appears once: the buttons carry only the action that fixes it ("Choose another base branch",
  "Retry loading the branches"), and the merge badge and counts show only for a comparison that loaded. `#norepo` is a
  repository with no branches: a card with a "See push instructions" link in place of the form. `#loadfail` is the same
  card with "Try again", for a listing that failed before the form was drawn. The introduction asks for two branches
  only when there are branches to choose. Choosing `daisy/scope-badges` as the base adds a Stack card to the sidebar,
  with the new pull request on top of #342, and "Stack 4 of 4" to the Details line on a narrow screen. It goes away for
  another base (`daisy/oauth-scopes` too, because #341 already has a Child), for a head that is in that Stack, and for
  the fork as head repository.
- **Other states.** Archived and mirror repo banners; binary file in `blob`; a Markdown file (`?state=markdown`) and an
  image (`?state=image`, `?state=svg`, `?state=lfs-image`) in `blob`; hidden-issue project card; form validation errors
  (`Alert` destructive) on every create page but `new_file.html` (submit a blank, `.git` or slash-ended path, or open
  `#error`); inline field errors on `login.html`, `register.html`, `new_repo.html` and `issue_new.html` (submit a blank
  field, or open `?error=1`; on `login.html` that state is the form-level "Email or password is incorrect." alert);
  one-time token and backup-code reveals.
- **Small notes and rows.** The pull request merge box's "No merge method … fits" line; the "Your review was requested."
  subscription note; the Markdown editor's `@` and `#` suggestion list and its restored-draft note; the saved-replies
  empty message; folded activity rows on `home.html` and `profile.html`.
- **Requests in flight and failed.** Mocks send no requests, so no button shows the busy spinner (`aria-busy`, from
  `static/htmx-busy.js`) and no failed save shows its error toast. The styles are shared: setting `aria-busy="true"` on
  a mock button draws the real busy state.
- **Filters and navigation.** `discussions.html?paged=1` draws the pager a list past 25 discussions gets. `?category=`
  on discussions, organization people and repository tabs, and the profile README call to action. The command palette is
  mocked in `shell.js` (⌘K, `/` or the header button), with sample data for its server modes, and so is the `?`
  shortcuts dialog with its `g i`/`g p`/`g n` and `j`/`k` keys.
- **Discovery.** `forgot_password.html?nosmtp=1` draws the reset page of an instance that can't send email, with the
  administrators it names, or the recovery contact button when one is set. `admin_settings.html?state=nocontact` and
  `admin_users.html?state=nocontact` draw the warning shown while email is off and no contact is set. `/setup`'s
  optional recovery contact field has no mock. Explore with no match ("No public repositories match your filters."), and
  the default branch of a repository with no commits, which stays a text box because the first push creates the branch,
  have no mock.
- **Other workflows.** Pull-mirror settings, a pending transfer, home load warnings, and PR diff error states.
- **Admin mode.** `admin_mode.html` draws the page in both states (add `?admin_mode=1` for the running one), and any
  mock with `?admin_mode=1` or `data-admin-mode` on `#cz-header` shows the "Acting as instance admin" banner and drops
  "Enter admin mode" from the user menu. `forbidden.html` draws the 403 page, with the superadmin hint behind
  `?admin_hint=1`. The identity dialog that "Enter admin mode" opens is drawn with its password factor only (type
  `wrong` for the inline refusal, or open `?identity_error=1`); `?identity_locked=1` opens it locked (titled for the
  lock, offering Sign out and Reset password) after too many wrong attempts, with Confirm disabled and the wait and
  unlock time.
- **Without JavaScript.** Any mock with `?nojs=1` applies the app's no-script stylesheet: controls marked `js-only`
  (palette openers, the theme toggle, the Markdown toolbar and Preview tab, the hint about images, Copy buttons, Go to
  file) hide, and the header shows its Search link and labelled Sign out. The page's own scripts still run.
- **Confirming in the identity dialog.** `settings.html`, `org_settings.html`, `account_settings.html` and
  `admin_user.html` load `identity-dialog.js`, which draws the same dialog for every form marked `data-confirm-identity`
  (password only, plus a two-factor code on `admin_user.html` and once 2FA is on in `account_settings.html`). Any
  password but `wrong` confirms; `wrong` shows the refusal inside the dialog, and `?identity_error=1` opens it that way
  (`?identity_locked=1` opens it locked). Not drawn: the provider and emailed-code factors, and the password change,
  OAuth consent and device approval pages, which keep their fields inline.
- **Admin.** The identity-confirm dialog (password, two-factor and provider factors), the SSO success and error banners,
  and users and audit-log pages beyond the first. The mock uses the generic confirm dialog instead.

## Differences found in the real app

Seen while porting, not fixed:

- A closed discussion has no UI: no banner, no Reopen, no "closed this" event. Only the locked state exists.

## Controls that are mocked or not wired

Server-side actions are faked in the browser: removing a collaborator, label, rule, webhook, deploy key or org member,
revoking a key, webhook deliveries, archive and unarchive, changing or deleting a repository (typed-name dialogs that
accept any password), leaving an org, deleting a comment, accepting or declining a transfer, create and delete branch or
tag, and Watch and Star toggles. They use the real confirm dialogs, toasts and empty states.

Some controls and forms have no behaviour. In particular:

- **Add forms and saves** in `settings.html`, `org_settings.html`, and `account_settings.html` (Add key, label, rule and
  webhook, Save changes, member Role selects, and Save profile): these do not persist changes; several forms suppress
  submission without feedback.
- **Code pages** share `code-nav.js`: `?path=` picks the folder in `tree.html` or the file in `blob.html` and
  `blame.html`. Every file but `router.go` and `access-control.md` holds a short sample.
- **File deletion** in `blob.html`: confirmation shows feedback but leaves the file displayed.
- **Mock-only state:** `?repo=private` on any repository page shows the header of a private repository.
- **Mock-only state:** `repo.html?outsider=ada` shows the header on a repository whose owner the viewer has no role
  with; the account menu then starts with a row for that owner. Only the header and the title name them.
- **Mock-only state:** `repo.html?state=empty` draws a repository with no commits as a writer sees it: clone URL with an
  HTTPS/SSH switch, push commands and "Create your first file". `home.html?state=new` draws the Get started steps of an
  account with no repositories, and `home.html?state=signed-out` the public list a visitor sees.
- **Mock-only state:** `home.html?state=quiet` draws Overview with nothing waiting. `#pulls`, `#issues` and `#mentions`
  open its other tabs.
- **Mock-only state:** `repo.html?fork=1` draws the strip under the header of a fork that is 2 commits ahead of and 3
  behind its parent, with the "Sync fork" button a writer sees.
- **Mock-only state:** `settings.html` draws three push mirrors at once, which a real repository shows one at a time per
  mirror: up to date, failing with an error, and succeeded with a "2 refs diverged" note. The Add dialog and each row's
  Edit dialog open, but saving does nothing. The card's disabled state (`mirror.enabled` off: a notice, no Add or Sync
  now) and the 10-mirror cap line have no mock.
- **Mock-only state:** `settings.html?navigation=locked` shows the Code navigation switch of a repository while the
  instance has it off, and `admin_settings.html?navigation=locked` the instance's switch while the server's
  configuration has it off.
- **Mock-only state:** `settings.html?state=tag-rule` opens the dialog that edits a tag rule. Every Edit there shows the
  same rule.
- **Mock-only state:** `settings.html?json=branches-choose` opens the import dialog of Branch protection, and
  `?json=repo-choose` the one of the Settings file card. In place of `-choose`, `-preview` draws the list of changes,
  `-stale` the same list after somebody changed a setting in between, `-same` a file that changes nothing, and `-error`
  a refused file. Tick "Remove" in the list to see what a removal costs. Any file you pick shows the same sample
  preview. Export downloads a sample file.
- **Mock-only state:** `admin_mirrors.html?state=off` draws the list with `mirror.enabled` off (the warning, no next
  sync); `?state=empty` draws an instance with no mirrors.
- **List rows.** `pulls.html`, `issues.html`, `discussions.html`, `actions.html`, `milestones.html` and `project.html`
  line their facts up in columns from `lg`, as the account tabs do, and fold them under the title below it. A pull
  request row has one status, the first thing that stops the merge: "Conflicts" on #338, though its review is also
  missing. "N unresolved" sits in the meta line (#341 and #338 in `pulls.html`; #341 and #319 in `my_pulls.html`).
  `search.html` keeps the stacked rows. A viewer who can't write sees the headings without the checkbox, as
  `issues_filtered.html` draws them.
- **Mock-only state:** `organizations.html?state=empty` draws the page for someone in no organization. `?repos=few`
  draws an organization with no repositories (an owner gets New repository) and one with a single repository.
- **Mock-only state:** `pulls.html?empty=open` empties the Open tab of a repository whose pull requests are in other
  states (it names them: "Also here: 1 draft, 2 merged, 1 closed"). `milestones.html?empty=open` and `?empty=closed`
  draw each tab's empty message (`#closed` opens the Closed tab). `repo_transfers.html` ends with its empty state once
  every offer is accepted or declined.
- **Mock-only state (spec `2026-12-15-list-filtering-and-triage`):** `my_pulls.html#q=is:ready+ci:passing` applies a
  search on load (Status and Checks menus, branch and review state on rows; `is:ready` reads "Ready for review" in its
  chip and a heading that says blocked rows can't merge yet, with no Open badge per row);
  `notifications.html#q=is:saved` or `#q=reason:review_requested` applies one to the inbox (search bar, Reason and
  Repository menus, Save star and Saved view; `#q=zzzz` is a search with no hits: "0/14" tab counts and the empty
  state's Clear filters); `project_board.html#q=label:ui` filters the board in the browser (also `assignee:`,
  `no:assignee`, `type:`); `#q=label:bug+label:bgu` adds a label no card has, listed ticked at the top of the Label
  menu.
- **Mock-only state (spec `2026-12-28-pull-request-access`):** `?may=approved`, `?may=anon` and `?may=banned` draw a
  page for someone the Contributions settings refuse: the line in place of the button in `pulls.html`, `issues.html` and
  `discussions.html`, the refused form in `pull_new.html`, `issue_new.html` and `discussion_new.html`, and the box in
  place of the comment form in `issue_detail.html`, `discussion_detail.html` and `pr.html#tab=conversation`
  (`contribution.js`). The **+** menu then loses its repository group. `compare.html#viewer=reader`, `#viewer=visitor`
  and `#viewer=banned` do the same there. `pr.html?may=author` tells the team that the author is banned. The settings
  themselves are `settings.html#contributions` (`repo_settings_contributions.templ`). Banning `daisy`, `rchen` or
  `priya` there, or adding `mallory` in `settings.html#collaborators`, opens the dialog that asks about the role or the
  ban.
- **Mock-only state (spec `2026-12-28-delete-conversations`):** `?deletion=author`, `asked`, `declined`, `waiting` or
  `reader` on `issue_detail.html`, `pr.html` and `discussion_detail.html` picks who looks and where a request stands (an
  administrator by default), `&dialog=delete`, `request` or `decline` opens the dialog, `&typed=wrong` shows a wrong
  number, and `pr.html?dialog=delete&pull=stacked` or `merged` its warnings (`deletion.js`).
  `issues.html?selected=1&dialog=delete` and the same on `pulls.html` open the dialog for several. `deleted.html` is the
  page left at the old address: `?as=admin` or `?as=private` for an administrator, `?kind=pull%20request` or
  `?kind=discussion`. The setting and the waiting requests are in `settings.html#contributions`.
- **Mock-only state:** `issues.html?selected=1`, `issues_closed.html?selected=1` and `pulls.html?selected=1` open with
  the first two rows ticked, which shows the bulk selection bar (Close or Reopen, then Label, Assignee and Milestone
  menus, and Delete; the first row has labels `bug` and `db` and assignee `daisy`, the second only `db`, so the menus
  show all, some and none). In the real app the checkboxes and the bar are drawn only for a viewer who can write to the
  repository. A menu item in the mock only flips its tick; nothing is saved.
- **Mock-only state:** `audit_log.html` filters its sample rows in the page. Pick an action that no sample row has, or a
  day range outside them, to see the filtered empty state with "Clear filters". The date fields open the browser's
  native picker where the app has the calendar field, and the sample has 11 rows, not 126.
- **Mock-only state:** `admin_users.html?dialog=invite` and `?dialog=newuser` open the Create invite link and Create
  account dialogs, `&state=link` shows the link (the invite's for neo@example.test, joining acme-corp as Owner), and
  `?dialog=invite&state=orgerror` the error for an unknown organization; the dialogs ask for the password first and show
  a canned link. `stars.html` pages 10 rows at a time, so its six stars show no pager.
- **Mock-only state:** `admin_repositories.html` and `admin_organizations.html` open outside admin mode; `?admin_mode=1`
  draws the banner and every row's actions. The filter form works on the sample rows (`?state=deleted` shows the Restore
  row, `?owners=none` the organization whose only owner is suspended), sorting does nothing, and `?dialog=` with
  `admin-transfer-repo`, `admin-archive-repo`, `admin-delete-repo`, `admin-org-owner` or `admin-delete-org` opens that
  dialog for the first row that has it. Nothing is saved.
- **Mock-only state:** `profile.html?state=other` draws another user's profile, with Follow in place of Share and no
  Settings tab; `?tab=followers` and `?tab=following` draw the two lists the header's counts link to (they have no tab),
  and `&empty=1` draws them empty.
- **Mock-only state:** `invite.html?state=invalid` draws the dead invitation with the recovery contact box
  (`contact-box.js`, shared by the pages below and `forgot_password.html`; `&contact=none` draws it with no published
  contact). `reset_password.html`, `verify_email.html` and `signup_complete.html` draw the shared dead-link layout with
  `?state=invalid` (and `?state=expired` for the first two); `&nosmtp=1` draws each for an instance that can't send
  email, with the "Ask an administrator" contact box (or, on sign-up, Create account), and `verify_email.html` adds
  `&signed_in=1` for the version that offers Send a new link, and `&signed_in=1&admin=1` with `&nosmtp=1` for a
  superadmin's, who verifies from the admin settings. `forgot_password.html?nosmtp=1&contact=none` draws the no-contact
  box.
- **Mock-only state:** `issue_new.html?chooser=1` shows the template chooser, each template's `about` under its name;
  `?template=bug_report` fills the form from that template's front matter (title, the `bug` label, an assignee) and
  body. Switching template after an edit asks with the browser's prompt, where the app uses its confirm dialog.
  `?chooser=1&config=1` draws the chooser for a repository whose `ISSUE_TEMPLATE/config.yml` turns blank issues off and
  lists contact links.
- **Mock-only state:** `milestone_detail.html?complete=1` draws an open milestone whose issues and pull requests are all
  closed: the All done callout with Close milestone, and each tab opens on Closed. `?edit=1` opens the title and
  description editors, where the list's Edit action lands.
- **Mock-only state:** `issue_detail_closed.html?reason=not_planned` draws an issue closed by hand as not planned (the
  Closed · not planned badge and the timeline event); `issues_closed.html` shows one row closed as not planned.
  `?visibility=private` on `issue_detail.html` and `issue_detail_closed.html` draws the Private badge.
- **Mock-only state:** `discussions.html?q=tracing+sort:comments` draws a search with its chip and result count, and
  `?q=zzz` the no-match state. `discussion_detail.html?size=many` has more participants than one row holds.
  `discussion_detail.html` draws replies as threads, with the inline Reply form; `?reply_to=2` opens the form for that
  reply, as the page does without Alpine.
- **Mock-only state:** `account_settings.html?smtp=off` shows the Email section with no outgoing email (no Add email
  button, the note instead).
- **Mock-only state:** passkeys. `account_settings.html?passkeys=none|continue|full|moved|ldap|host|off` draws the
  Passkeys row with none, one made for an old hostname, an LDAP account, the page opened at another address, and an
  unusable `server.base_url`. `admin_settings.html?passkeys=http|moved` draws the matching warnings,
  `login.html?passkey=failed|sso|host` the refusals, `totp_verify.html?passkey=1` (`&locked=1`) and
  `reset_password.html?passkey=1` the passkey button. The browser's own prompt can't be mocked: the buttons go straight
  on.
- **Mock-only state:** `account_settings.html?signing=empty` shows the Signing keys section with no keys.
  `?signing=removed` opens the "Removed keys" disclosure. Remove, Revoke and Restore move a key between the lists and
  the disclosure in the browser only (Restore asks for a password but accepts any); the Add signing key dialog switches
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
  back to Overview for anyone else. `?tab=people` shows the People tab as an owner sees it, `&viewer=member` as a plain
  member does (roles as text, no Invite or Remove), and `&q=` and `&role=` filter its eight sample rows in the page; a
  query matching none draws the empty state. `?viewer=outsider` drops what only members get: People, Teams and Settings.
  `?tab=repositories` and `?tab=packages` draw those tabs, and `org_settings.html` and `account_settings.html` sit under
  the same header and tabs. `czOwnerHead()` in `shell.js` draws that header for all five pages; location, email,
  followers and the other facts are in the side panel on Overview only.
- **Mock-only state:** `org_profile.html?tab=teams&teams=none` shows the Teams empty state, and
  `org_profile.html?tab=teams&team=platform` opens a team inside the tab (`&team=docs` and `&team=design` too), whose
  side panel shows one section at a time. `&viewer=member` on it draws the read-only page a member who is not an owner
  gets (no Settings tab, no Repositories section: grants name private repositories).
- **Mock-only state:** `org_profile.html?state=empty` shows the overview of an organization with nothing public (an
  owner gets New repository), and `org_profile.html?tab=teams&team=platform&repos=none` the Repositories section when no
  repository is left to add. Removing every token in `account_settings.html` shows the token empty state.
- **Mock-only state:** `new_file.html#preview` fills a sample file and opens Preview changes. In `gist_new.html` and
  `gist_edit.html`, type a `.md` filename to get the Markdown tools back.
- **Push rules on a commit.** The three file pages show the message pattern under the commit message, which the app does
  only when the repository has one. `edit_file.html` has a Protected path state: no Commit to, and Commit changes is
  disabled. `pr.html#merge=push-rules` is the merge box of a fork's pull request that a push rule refuses.
- **Mock-only state:** `commits.html#q=author:daisy+since:2026-05-09` filters the sample rows in the browser (any
  `author:`, `since:`, `until:`, `merges:only|hide` and text, with the bad-token notice for `since:march`);
  `#state=empty` and `#state=truncated` draw the two states the app reaches only with a filtered search that matches
  nothing or stops at the 10,000-commit cap. The app submits each popover as a GET and renders the result on the server.
- **Mock-only state:** `refs.html#tags` opens the Tags tab, which the app serves at `/refs/tags`. `v0.1.0` has no
  Delete, as for a tag whose rule refuses the viewer. `refs.html#q=dependabot` searches the branches and
  `refs.html#tags&q=rc` the tags; the data holds a capped `2,000+` row and a "No shared history" row. The real page says
  "No shared history" only when both histories fit within the 2,000-commit cap.
- **Mock-only state:** `upload_file.html#many|one|error` fills the list with sample files (several, or one) or shows a
  refused batch. The app reaches the list by choosing or dropping files, and the refusal only from a submit the server
  turns down; its client checks catch a duplicate or an over-limit file before sending.
- **Mock-only state:** `release_detail.html#draft` is the page of a saved draft, with Publish release and its dialog.
- **Mock-only state:** `gist_detail.html?owner=daisy` is another person's gist, as the rows of `gists.html` open it.
- **Mock-only state:** `commit.html#menu=open` opens the Download menu (`.patch` and `.diff`); its links go nowhere in
  the mock. `commit.html#files=many` adds 57 outline entries of every status, which brings the filter field (the app
  shows it above 20 files); the extra entries all link to the first diff. The mock marks the first entry
  `aria-current="location"`. `commit.html#view=split` opens the split layout, which the mock builds in the browser from
  the unified tables (the app renders both on the server), and `#viewed=1` ticks the first two files as viewed;
  `package-lock.json` stands for a file over 400 changed lines, collapsed by default, with a 12-line sample body.
- **Mock-only state:** `owner_packages.html?state=list|manage|delete|relink` shows the tab to anyone but the path owner,
  to the path owner (Delete and Re-link per row, and a package in a private repository they cannot read, named but not
  linked), and the two dialogs. Delete and Re-link only toast. The organization bar's Packages tab and
  `org_profile.html` link to this page, which stands for an organization too. `account_settings.html` and
  `org_settings.html` show the package line with a quota; the real pages show usage alone when the quota is `0`.
- **Mock-only state:** `unsubscribe.html?link=thread|all|invalid` shows the confirm page for a thread link, for an
  all-email link, and for an invalid or expired link. `search.html?state=error` shows a failed query, with the issues
  group missing, and `search.html?q=oauth&type=bogus` shows the notice that names an unknown type and lists the valid
  ones.
- **Mock-only state:** `admin_access_policies.html?state=on|off|confirm` shows the allowlist with rules, with none, and
  with the confirm dialog open.
- **Mock-only state:** `sso_settings.html?scim=off|new|token|on|warn` shows the SCIM card off, on with no request yet,
  with a token just created, with conflicts, and on while SAML is off; without `scim` SAML was never set up, so SCIM
  can't be turned on. `?link=verified|unverified|superadmin` opens the Link dialog, two accounts at once when separated
  by a comma, and `?groups=off|saml|scim` picks where groups come from. `admin_user.html?u=rchen` is a provisioned
  account and `?u=lena` one SCIM suspended.
- **Mock-only state:** `package_detail.html?state=container|private|generic|delete|mismatch|relink|quota` shows a
  container package, one in a private repository, a generic package, the Delete tag dialog, a package after a transfer,
  the Re-link dialog, and the quota-reached notice. `repo_packages.html?state=list|publish|empty` shows the list, the
  open publish panel, and no packages.
- **Mock-only state:** `repo_import.html?id=1&state=` shows the status page as
  `queued|copying|running|waiting|paused|private|cancelled|done|report|failed|warning`; without `state` it plays an
  import of the code alone. `repo_import.html?more=1` opens the form with every option ticked and a private host,
  `&source=github|gitlab` with the token steps of that site, which are those for packages, `?sync=1` with the repository
  kept in sync. `my_repositories.html?imports=running|ended|mixed` shows the Imports button.
  `repo.html?import=running|paused|reader|done` shows the "Still importing" banner, `reader` without its link and `done`
  only the link in About. The author states of `issue_detail.html`, `pr.html`, `issues.html`, `pulls.html`,
  `discussions.html`, `discussion_detail.html`, `releases.html` and `release_detail.html` show an outside author, one
  offered to the viewer (`?author=offered`) and one the viewer has claimed; in the last two states `pr.html` opens as
  `#viewer=author`, without Review changes. All of these are in the page's Mock state button.
- **Mock-only state:** `release_new.html` and `release_detail.html` switch their Assets card with `?state=`:
  `queued|uploading|partial` on the new release, `empty|uploading|error` on a saved one.
- **Team grants:** the Repositories section of the opened team in `org_profile.html` changes and removes rows in the
  page only. The Collaborators card in `settings.html` shows two read-only "via team" rows, which the real page lists
  only for an organization repository.
- **Links to a page with no mock:** `org_profile.html` "Repositories" tab, and any link to a page in the table above.
- **Auth states:** the sign-in error banner, the email-first signup flow, expired and invalid reset or verify links, and
  the Sign-in page with Forgot password? absent (it is always shown now).

## Deliberate differences from the real app

- **Badge colours.** `badges.html` lists what each colour means and has no route: green is good, purple finished, red
  failed or blocking, amber worth a look, solid blue changed since you looked, solid black or white new, grey quiet, and
  an outline a fact. Every mock follows it.
- **Buttons.** `buttons.html` says which button to use and has no route: solid for the one main action of an area, white
  with an edge for the rest, plain for small tools, a red edge to ask and solid red to delete, green for merging only.
  Every mock follows it.
- **Sidebars.** `sidebars.html` lists the four cards a sidebar is built from and has no route: titled, grouped, buttons
  and navigation. Every mock and every page of the app follows it.
- **Projects list progress.** `project.html` writes "2 of 8 in Done" as fixed text. The real page counts the cards in
  the board's last column against all its cards and names that column, so a board whose last column is "Shipped" reads
  "N of M in Shipped"; the bar is hidden for a board with no cards.
- **Project board cards.** Every card opens the card dialog, with the linked issue or PR shown as a link inside it. In
  the real app only note cards open the dialog; a linked issue or PR card navigates straight to that item. Its project
  menu edits, closes and deletes in the page only, and the card dialog's footer never shows "Saving…" or a failed save.
- **CI mocks.** `actions.html`, `actions_run.html`, `actions_environments.html`, `actions_environment.html`,
  `pr_checks.html` and `repo_settings_ci.html` carry a dashed "Mock state" bar (or `?state=` and
  `?role=reader|writer|admin`) that switches states and the viewer's role in the page. The real pages derive both from
  the data and the session, and have no such bar. The deployment states of `actions_run.html` fix who may decide:
  Approve goes to the wait timer state, Reject shows a toast.
- **Actions and called workflows.** Four states of `actions_run.html` show them: a Run with a called Workflow, one that
  fetches, one whose sources could not be loaded, and a Job whose source was withdrawn. The real page reloads by itself
  when the fetch ends, and the mock stays.
- **Log viewer.** `actions_run.html` draws the log bar, per-line times and line ranges over its short sample logs. The
  "Showing lines 1–5,000 of 41,230" window note appears in the Log truncated state only, search counts the marks on the
  page where the real page asks the server for the whole log, and "Copy link" shows a toast instead of using the
  clipboard. The mock has no Load earlier lines (it appears once a window starts past line 1) and no Step outside the
  loaded window.
- **Repository runners.** `settings.html` carries the Runners section; `repo_settings_ci.html` draws it inside the full
  CI/CD page, as the real settings page now does, with the enable toggle and secrets above it.
- **Caches card.** `repo_settings_ci.html` lists five caches. The real page lists the 50 most recently used and adds
  "Showing the 50 most recently used of 123" past that. Caching off still lists caches saved before it was turned off.
- **Organization CI/CD.** `org_settings.html` carries the secrets and runners cards of an owner's page with no mock
  state for CI off or no secret key; the real page hides the section while `ci.enabled` is off and
  `repo_settings_ci.html` lists inherited organization secrets always, where the real page lists them only when the
  owning organization has any.
- **Run page timestamps.** The log stores no per-line times, so the Timestamps toggle shows when each Step started, in
  its header. The mock shows the same. Line numbers run through the whole Job, so `#L42` is one anchor per Job.
- **Repository settings webhooks.** `settings.html` always shows "An organization webhook also fires for this
  repository"; the real page renders it only when the owning organization has a webhook, and never for a personal repo.
