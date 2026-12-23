# One toolbar, commit ranges and review from every tab

Created: 2026-12-23
Category: enhancement
Status: done
Blocked by: 22

Spec: [../spec.md](../spec.md).

## What to build

Files changed has less around the code, can show one commit or a range of them, and a review can be started or finished
from any tab.

## Decisions

- **A commit shows only that commit.** “Everything up to a commit” is a range in the form below the list.
- **Two ways to “since your review”.** The side panel keeps its filter, and the changes menu has it too.
- **A new count replaces the total.** A tab shows “4 new” or “1 changed” when there is something new, else the total.
  The line counts are gone, and the label is “Files”.
- **Full width widens the code only.** The header, the tabs and the toolbar keep their width.
- **A range that stops before the latest commit has no comments and no Viewed marks.** Both belong to the latest
  version.
- **One Review changes button.** It sits beside Add comment on every tab, and beside Edit and Code on phones. The copy in
  the Overview sidebar is gone.

## Scope

- The design is `mockups/pr_files.html`, with `#from=<sha>&to=<sha>` for ranges.
- One View menu holds the layout, full width, single file, wrapping, whitespace and folded comments.
- The side panel starts level with the code. The changes menu, unresolved and View share one row in line with the tabs.

## Acceptance criteria

- [x] One commit, everything up to one, and any range open from the menu and from a link, also without JavaScript
- [x] What a commit brought in from the base is left out of a range
- [x] A commit that a force push removed shows all changes and says why
- [x] Expanding lines in an old range reads the file at that commit
- [x] Review changes, or Finish review with its count, is on every tab, by the same rules as before
- [x] The View menu stays open while options change, and full width is remembered
- [x] Mock and page match at 1440, 820 and 390, in light and dark
