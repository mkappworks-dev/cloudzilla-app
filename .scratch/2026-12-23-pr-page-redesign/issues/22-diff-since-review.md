# Show only the diff since your review

Created: 2026-12-23
Category: enhancement
Status: ready-for-agent
Blocked by: 15

Spec: [../spec.md](../spec.md).

## What to build

A reviewer who comes back can see just what changed since their review, not the whole diff of every file that changed.

## Decisions

- **The base's changes are hidden.** The file as reviewed, with the base's changes merged into it line by line, is
  compared with the head. A file whose hidden changes matter says so. Where the pull request and the base changed the
  same lines, the file shows its whole diff and says why. A file only the base changed still counts, and says so.
- **Comments go on added and unchanged lines.** Those are lines of the head, so a comment there is an ordinary thread.
  Removed lines come from the version that was reviewed and take none.
- **The switch sits under the filter.** “N changed since your review” opens on “Only new changes”, with “Whole files”
  beside it.
- **A file that dropped out of the pull request counts.** Only new changes lists it as “No longer changed” and shows
  what was undone. The sidebar no longer says the review is up to date.

## Scope

- The design is `mockups/pr_files.html#show=changed`, with `&since=all` for every case.
- `/files?show=changed` is Only new changes and `/files?show=files` is Whole files. The server renders both, so they
  work as links and without JavaScript.
- The panel's file, viewed and line counts cover the files listed. The Files changed tab keeps the full totals.
- Conversations on lines in view and Outdated ones show. The others become one line with their number and a link to the
  whole file. “N unresolved” counts the ones on the page.
- Below `lg`, where the panel is folded, a line above the diff says that only the new changes show.
- `pull_reviews.reviewed_base_sha` records where the pull request's diff started when it was reviewed. In a Stack the
  base branch is itself rewritten, so it can't be worked out later. Without it, the merge base of the reviewed commit
  and the base branch stands in.

## Acceptance criteria

- [ ] A push after a review shows only the lines it changed
- [ ] After an update from the base, and after a restack, the base's lines are left out
- [ ] A file whose lines both sides changed shows its whole diff and says why, and so does a file only the base changed
- [ ] A file dropped from the pull request counts on every tab and in the sidebar, and shows what was undone; one whose
      changes landed on the base does not count
- [ ] The count is the same on every tab as the number of files listed
- [ ] A comment on a new line is on the same line of the whole diff; a removed line offers none
- [ ] Someone with no review, an unreadable reviewed commit or an up-to-date review gets the whole diff from both links
- [ ] Both views work without JavaScript, with a large pull request and after switching inside a Stack
- [ ] Mock and page match at 1440, 820 and 390, in light and dark
