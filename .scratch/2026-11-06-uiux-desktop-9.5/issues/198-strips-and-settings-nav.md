# Strips still cut labels; settings sub-nav at 820 is a long strip

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex findings 22 and 69; Claude shard 1 (finding 14), shard 2 (35 and 36), shard 3 (28 and 29), shard 4 (23 and 37) and shard 7 (33). States `home`, `attention`, `my-pulls`, `org-profile`, `admin-users`, `sso-settings` at 820 and 390; `settings-tokens`, `settings-packages`, `org-settings-selects` at 820.

## Problem

After ticket 181 strips start on a whole tab, but their far edge still cuts words ("Mile…", "Discussio…", "Single sign-o…") and some reviewers saw no cue that they scroll. At 820 the account and org settings sub-navigation becomes a strip of about 15 items that ends mid-word ("Transfer ow…") with red danger items inside it.

## Scope

- A visible scroll cue on every strip that overflows (fade plus chevron, or a "More" overflow)
- Use the phone Section picker for settings sub-navigation at 820 too

## Acceptance criteria

- [ ] At 820 and 390 every overflowing strip shows a cue
- [ ] At 820 the settings pages use the Section picker
- [ ] Mock and real match in both themes
