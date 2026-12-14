# Releases, discussions and closed-state wording

Created: 2026-12-14
Category: enhancement
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/work-item-page-polish` | `.worktrees/fix+work-item-page-polish` | — | polish (wave 7 findings) | M | Content +0.2, Visual +0.1 |

## Problem

1. Release detail says "Assets 1" (the source zip) and "No files attached yet" in one panel; Delete release is as heavy as Mark as pre-release (`release`; both).
2. The release list repeats the version as heading and tag chip, shows one date for all, and each card repeats a "What's changed" heading (`releases`, `repo-releases`; both).
3. Closed issues all show a red cross that reads as an error, a locked issue uses a colour padlock emoji, and the close dialog has no reason (`issues-closed`, `issue-close-dialog`; both).
4. Mark as answer shows under every reply in every category; Lock discussion sits beside Comment without saying what it stops; reply actions are hidden (`discussion-answers`; both).

Shot names refer to the wave 7 capture (spec.md, Comments, 2026-12-14).

## Scope

- Separate "Source archives" from "Attached files" and count only the latter; Delete as an outline.
- Show the tag chip only when it differs from the name; add author and asset count; drop the repeated heading.
- A calmer closed icon, a line-icon lock and a close reason (completed, not planned).
- Mark as answer only in Q&A categories; separate Lock from the composer with a one-line consequence; show reply actions.

## Acceptance criteria

- [x] Each item in Scope done
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 7 re-score): opened by ticket 22.

2026-12-14 (implemented): Release detail: the card is "Attached files" (count excludes the source archive) with the source zip under its own "Source archives" sub-heading; an empty list says so for readers too; Delete release is a transparent destructive outline. Release list: the tag chip shows only when the name differs from the tag, a line adds author and attached-file count, and a leading "What's changed" heading is stripped from the list body (the detail page keeps it). The "one date for all" finding is not changed: the date column already reads each release's own `published_at`, so identical dates came from the seed. Issues: the closed icon is a muted check-circle instead of a red cross, the private-issue padlock emoji is a line icon, and the close dialog asks for a reason. Decision: the reason is stored on the close event (`issue_events.reason`, migration 165; `PATCH .../issues/:number` takes an optional `reason` of `completed` or `not_planned`) and the timeline reads "closed this as not planned"; the issue's own state is unchanged. Discussions: Mark as answer shows only in the Q&A category (an existing answer can still be unmarked after a category change); Lock moved out of the composer into its own row saying "Locking stops new replies until the discussion is unlocked", with a line lock icon; the bare "+" reaction trigger now reads "+ React" with an accessible name. Reply actions were not otherwise hidden in the markup, so that finding is covered by the labelled reaction trigger.
