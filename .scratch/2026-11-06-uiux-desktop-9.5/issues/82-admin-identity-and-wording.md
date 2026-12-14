# Admin area: say where you are, what applies at once, and what Send invite does

Created: 2026-12-14
Category: enhancement
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/admin-and-auth-polish` | `.worktrees/fix+admin-and-auth-polish` | — | polish (wave 7 findings) | M | IA +0.1, Content +0.2, Interaction +0.1 |

## Problem

1. The admin tab strip sits under the normal header with no "Administration" label and no sign that admin mode is on or when it ends; the admin mode page is a left-hugging block with the right side empty (`admin-*`, `admin-mode-page`; Claude).
2. Admin settings and SSO settings run more than two screens with no section index (`admin-settings`, `sso-settings`; Codex). Switches sit above sections with their own Save buttons and nothing says the switches apply at once.
3. The page says the instance cannot send email, but the button says "Send invite" (`admin-settings`; Codex).
4. The suspension reason has only a placeholder, and Delete looks armed while its typed confirmation is blank (`admin-user`; Codex).

Shot names refer to the wave 7 capture (spec.md, Comments, 2026-12-14).

## Scope

- A persistent "Admin" label on admin pages, with "admin mode ends in N min" when it is on.
- Section anchors or a side index on admin settings and SSO; "Changes apply immediately" beside the switches.
- "Create invitation link" when no email is configured, with where to share it.
- A persistent label for the suspension reason and a disabled look for Delete until the confirmation matches.

## Acceptance criteria

- [x] Each item in Scope done
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 7 re-score): opened by ticket 22.

2026-12-14 (implemented): `adminTabs` now opens with an "Administration" label that says "Admin mode is off" (with an Enter
link) or "Admin mode ends in N minutes", and the admin mode page gained the tabs and a two-column layout with the action in
a card. Admin settings and SSO have an "On this page" index with `scroll-mt-6` anchors; the settings and SSO copy says the
switches apply immediately. Invitations never send email (the service only stores a token), so the button always reads
"Create invitation link" and the card says to copy and send it, rather than switching on whether SMTP is configured. The
suspension reason has a visible label and Delete account is disabled (Alpine) until the typed name matches; the server still
checks it.

2026-12-14 (follow-up): at review, the section index on admin settings and SSO became the settings side menu that
account, repository and organization settings use (`adminSettingsLayout`), so `settings-sections.js` shows one section
at a time and a `#section` link opens it.

2026-12-14 (follow-up): at review, the "Administration" line above the admin tabs became an **Admin mode** tab after
Runners that shows "off" or when admin mode ends, and "You are a normal user right now." moved under the admin mode
page's bullet list.
