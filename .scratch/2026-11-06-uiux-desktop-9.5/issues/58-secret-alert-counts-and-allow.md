# Secret alert counts and the allow actions

Created: 2026-12-12
Category: enhancement
Status: needs-triage
Blocked by: —

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/secret-alert-counts-and-allow` | `.worktrees/fix+secret-alert-counts-and-allow` | — | polish (wave 4 findings) | M | Interaction +0.1, Content +0.1 |

## Problem

1. The Security tab counts open alerts (1) while the alert list's Open tab counts 2 (an alert plus a blocked push),
   explained by a long note (`secret-alerts`).
2. "Allow as used in tests" and "Allow as false positive" sit as two equal buttons under a dense amber paragraph and
   lift a push protection block with no confirmation (`secret-alert-2`).

Shot names refer to the wave 4 capture (spec.md, Comments, 2026-12-12).

## Scope

- The subnav and the Open tab count the same thing, or the blocked pushes are their own group with their own count.
- The allow actions become one "Allow…" menu whose choice opens a confirm dialog naming the consequence.

## Files

- `pages/security_secret_alerts.templ`, `pages/security_secret_alert.templ`, `fragments/repo_subnav.templ`; mocks

## Acceptance criteria

- [ ] Each item in Scope done
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-12 (wave 4 re-score): opened by ticket 22.
