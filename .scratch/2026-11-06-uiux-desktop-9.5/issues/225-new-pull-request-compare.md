# New pull request: dead-end head branch, cut names, stale introduction

Created: 2026-12-22
Category: bug
Status: done

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex findings 20 and 73; Claude shard 2 (6 and 7), shard 3
(15 and 16), shard 5 (10–12) and shard 7 (19). States `new-pull`, `pull-new-compare*`, `pull-new-missing-base`,
`pull-new-empty-repo`, `pull-new-listing-failed`, `w11-pull-new-cross-fork`, `w12-pull-new-metadata`.

## Problem

The page preselects the first branch that is not the base (`defaultHead` in
`internal/handler/pull_new_page_handler.go`), which here has nothing to merge, so it opens on two disabled buttons. At
390 the head repository cuts to "beatriz-fischer/brave-re…"; at 820 Base sits alone beside two stacked fields. The
introduction still asks for two branches when there are none or when they failed to load.

## Scope

- Preselect a head branch that is ahead of the base, newest push first, or none
- Repository and branch names read in full at 820 and 390, with base and head repositories both named on a cross-fork
  comparison
- The three fields stack in one column at 820
- The introduction fits the empty and failed states

## Acceptance criteria

- [x] With one branch ahead of the base, the page opens on that comparison
- [x] At 390 no repository name is cut
- [x] Mock and real match in both themes

## Notes

- Git keeps no push time per branch, so "newest push" is the newest tip commit. The 20 newest tips are checked.
- With one branch ahead the page opens on it; with none, the picker starts on "Choose a branch" and submitting is off.
- A listing that failed before the form was drawn used to say "This repository has no branches yet". It now says the
  branches couldn't be loaded, with Try again.
- The pickers stack in one column below 1280, not only at 820, so the two sides always have room for their names.
