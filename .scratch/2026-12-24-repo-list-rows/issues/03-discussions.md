# Discussion list lines up in columns

Created: 2026-12-24
Category: enhancement
Status: done

Spec: [../spec.md](../spec.md). Mocks: `discussions.html`, `discussions_answered.html`, `discussions_closed.html`.

## What to build

Rebuild `discussionRow` in `pages/discussions.templ` with columns for category, participants, status, replies and opened. The date is still the day the discussion was opened, so the word "answered" in front of it goes.

## Acceptance criteria

- [x] Answered and Locked show in the status column, both when both apply
- [x] The participants list opens in place without opening the discussion
- [x] A discussion without a category or replies renders cleanly
- [x] Matched search text is still marked, and paging still works
- [x] `docs/list-pattern.md` no longer says discussion rows write "Participants" beside the avatars
- [x] Matches its mocks in light and dark at 1440, 820 and 390, with no sideways scroll
