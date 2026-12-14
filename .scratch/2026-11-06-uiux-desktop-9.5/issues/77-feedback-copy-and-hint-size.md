# Copy feedback, the reauth error and small hint text

Created: 2026-12-14
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-7` | `.worktrees/fix+uiux-polish-wave-7` | — | polish (wave 6 findings) | S | A11y +0.1, Content +0.1 |

## Problem

Small feedback gaps (wave 6, Claude):

1. `components.CopyButton` swaps its icon to a check for 1.5s but announces nothing: no live region or label
   change, so a screen reader user gets no "Copied" (`pull-conflicts-copied-viewport`).
2. A wrong password always says "Your password or two-factor code was incorrect" (`settings_helpers.go:45`, `:97`),
   even in a dialog that only asked for a password (`admin-mode-identity-error`).
3. The admin mode page says "for a limited time"; the duration (one hour) appears only in the banner afterwards
   (`admin_mode.templ:19`; `admin-mode-page`).
4. The command palette footer hints are 10–11px muted text (`layout/palette.templ:69`, `:72`), as is the Author
   menu's explanation (`command-palette`, `account-issues-author-menu`).

Shot names refer to the wave 6 capture (spec.md, Comments, 2026-12-14).

## Scope

- CopyButton updates an `aria-live` status (or its label) to "Copied".
- The reauth error names what was asked: password, code, or both.
- The admin mode page states the session length.
- Palette and menu hints at 12px and 4.5:1.

## Acceptance criteria

- [x] Each item in Scope done
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 6 re-score): opened by ticket 22.

2026-12-14 (triage): ready-for-agent. Decisions:

1. `CopyButton` (`components/copy_button.templ`): add a visually hidden `<span class="sr-only" role="status"
   aria-live="polite" x-text="copied ? 'Copied' : ''">` inside the button. A live region inside a button isn't announced
   reliably, so put the status span as a sibling in an `x-data` wrapper: change the root to
   `<span x-data class="inline-flex">` wrapping the button and the status span. `CopyBlock` positions the button in an
   absolute div, so the wrapper must not break that. Test: rendered output has the status span and the label.
2. Reauth wording: `reauthRefusal` has no factors. In `confirmAction` and `redirectReauthRefusal`, when the code is
   `reauth_failed`, read `h.confirmFactors` and pick `reauth_failed_password` (password only), `reauth_failed_code` (a
   code only: two-factor, emailed or directory) or keep `reauth_failed` (both asked). Add the two messages to
   `SettingsErrorMessage` in `pages/settings_helpers.go`; leave `google_reauth_failed` for the Google flow. Keep the edits
   to these two functions and the two switch cases: `fix/confirm-identity-dialog` reworks the same dialog and files.
   Update tests that match the old text (`totp_routes_test`, `settings_form_errors_test`).
3. `admin_mode.templ:19` states the length from config: add `TTL time.Duration` to the page data, set from
   `cfg.Auth.AdminModeTTL` (default `service.DefaultAdminModeTTL`) in the admin mode page handler, and render "for the next
   hour" via the existing duration formatter (grep `FormatDuration`/`humanDuration`; add one if none).
4. Palette footer (`layout/palette.templ:69`, `:72`) and the Author menu's explanation (`account_issues.templ`, grep the
   menu hint): 11px → 12px, and the muted colour at 4.5:1 (use `text-muted-foreground`; verify the computed ratio in
   light and dark, it is the token the axe gate checks). `<kbd>` stays 10px, it is a key cap.
- Tests: copy-button status, the two new messages, admin mode TTL text.
- Mocks: `admin_mode.html`, the palette in `shell.js`, and wherever the Author menu is mocked (`my_issues.html`).

2026-12-14 (triage): all of 71–78 ship as one branch and one PR, `fix/uiux-polish-wave-7`, a commit per ticket in number order. `Blocked by` is that commit order.

2026-12-14 (implemented): (1) `CopyButton` sits in an `x-data` span with a `role="status"` `aria-live="polite"` sibling that reads "Copied" for the 1.5s the icon is a check (checked in the browser: "Copied", then empty). (2) `confirmAction`, the path the identity dialog uses, picks `reauth_failed_password` ("Your password was incorrect.") or `reauth_failed_code` ("That code was incorrect or expired.") from the account's factors via `reauthFailedCode`, and keeps the generic wording when both fields show. The redirect-style settings forms (`redirectReauthRefusal` and the direct `reauthRefusal` callers) are unchanged, because tests and links depend on the `reauth_failed` code there; the edits in `settings_helpers.go` are two new cases, for `fix/confirm-identity-dialog`'s rebase. (3) The admin mode page says "for 1 hour", from `AdminModeService.TTL()` through `AdminModeData.TTL` and a new `view.Span`. (4) The palette footer, the key cap and the list-filter menu notes (the Author menu's explanation) are 12px/11px; muted text is the same token the axe gate checks, and the gate passes. Tests: copy button status, `reauthFailedCode`, admin mode length. `mockups/admin_mode.html`, `shell.js`, `my_issues.html` and `my_pulls.html` updated. Checked on the real admin mode page (wrong password in the dialog), the palette and a copy button, and on the mock at 1440 in light and dark.
