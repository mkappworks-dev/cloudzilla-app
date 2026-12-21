# Re-score and polish after each wave

Created: 2026-11-06
Category: enhancement
Status: ready-for-agent
Blocked by: 08 (wave 1), 14 (wave 2), 19 (wave 3)

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-<n>` | `.worktrees/fix+uiux-polish-wave-<n>` | `fix(ui): polish findings from wave <n> re-score` | after each wave | M | closes the gap to 9.5 |

## Problem

The scoped tickets reach about 8.4. The rest is the long tail the reviewers find on the next pass.

## Scope

- Re-run the desktop harness (spec.md) and both reviewers (Claude and Codex) with the same brief as the first audit.
- Append scores to spec.md under Comments.
- Turn every finding that keeps a dimension under 9.5 into a ticket in this folder; small ones go straight into the polish PR.

## Files

- varies

## Acceptance criteria

- [x] Scores recorded per wave (waves 1–6, spec.md Comments)
- [ ] Each dimension ≥ 9.5 by both reviewers after wave 3

## Verification

Same harness and brief as the 2026-11-06 audit.

## Comments

2026-11-06 (triage): ready-for-agent.

2026-11-06 (wave 1): scored by Claude and Codex, 8.00 and 7.25 (mean 7.63); details in spec.md Comments. Small findings
fixed in `fix/uiux-polish-wave-1`, the rest are tickets 24–31, and findings in running tickets' files are comments on
10–14 and 20. Stays `ready-for-agent`: waves 2 and 3 repeat it, and the "≥ 9.5 after wave 3" criterion is open.

2026-11-12 (wave 2): scored by Claude and Codex, 7.25 and 7.59 (mean 7.42), below the 8.2 target and wave 1's 7.63;
details and harness notes in spec.md Comments. Small findings fixed in `fix/uiux-polish-wave-2`, the rest are tickets
32–40, and findings in open tickets' files are comments on 24, 25, 27, 28, 29 and 31. Stays `ready-for-agent`: wave 3
repeats it, and the "≥ 9.5 after wave 3" criterion is open.

2026-12-11 (wave 3): scored by Claude and Codex, 7.88 and 8.53 (mean 8.20), up from 7.42 but short of 9.5 on every
dimension; details and harness notes in spec.md Comments. Small findings fixed in `fix/uiux-polish-wave-3`, the rest are
tickets 41–50. Stays `ready-for-agent`: the "≥ 9.5 after wave 3" criterion is not met, so a wave 4 re-score follows
41–50.

2026-12-12 (next-steps ticket 26): the wave 4 Accessibility checks add keyboard focus after in-place swaps. Press Enter on
Star, Watch, an issue's Pin and Lock, and a token's Revoke; focus must land on the new control (or the Tokens heading),
never on `<body>`. See "Focus After a Swap" in `docs/htmx-patterns.md`.

2026-12-12 (wave 4): scored by Claude and Codex, 8.41 and 8.94 (mean 8.67), up from 8.20 but short of 9.5 on every
dimension (lowest Accessibility 8.25, highest Dark mode 9.0); details and harness notes in spec.md Comments. The focus
check passes: Enter on Star, Watch, Pin, Lock and Revoke never leaves focus on `<body>`. Small findings fixed in
`fix/uiux-polish-wave-4`, the rest are tickets 53–61. Stays `ready-for-agent`: a wave 5 re-score follows 53–61.

2026-12-13 (wave 5 re-score): 8.70 (Claude 8.44, Codex 8.97), up from 8.67; no dimension at 9.5. Scores and harness
notes in spec.md Comments; findings opened as tickets 63–70 (`needs-triage`). Stays open for the next wave.

2026-12-14 (wave 6 re-score): 8.89 (Claude 8.63, Codex 9.16), up from 8.70; no dimension at 9.5 (highest Dark mode 9.13,
lowest Accessibility 8.5). Scores and harness notes in spec.md Comments; findings opened as tickets 71–78
(`needs-triage`). Stays open for the next wave.

2026-12-14 (wave 9 re-score): 8.63 at 1b30b181, one reviewer (Claude Opus 5.5) over 145 states in both themes, up from
wave 7's 8.31 mean; no dimension at 9.5. Wave 8's tickets hold except ticket 81's project progress label (regression,
ticket 102) and the forms ticket 85 missed (103). Scores, the per-ticket check and the branch grouping are in
audit.md; findings opened as tickets 99–108 (`ready-for-agent`). Stays open for the next wave.

2026-12-15 (wave 10 re-score): 8.46 at 6ef1050e (Claude 8.38, Codex 8.53), two reviewers over 161 states in both themes;
no dimension at 9.5. Tickets 99–118 hold except the account Pull requests count of 107 (ticket 122); ticket 98's keyboard
pass passes. Scores, the per-ticket check, feature gaps and the branch grouping are in audit.md; findings opened as
tickets 119–137 (`ready-for-agent`). Stays open for the next wave.

2026-12-18 (wave 11 re-score): 8.09 at 37c74727 (Claude 8.14, Codex 8.03), two reviewers over 208 states at 1440, 820
and 390 in both themes; no dimension at 9.5. Down 0.37 from wave 10, which scored 1440 only: most findings are at 820
and 390 (tablet and phone 7.15, kept out of the mean). Scores, findings, feature gaps and the harness are in audit.md;
findings both reviewers named are tickets 139–147, fixed on `fix/uiux-polish-wave-11` with ticket 138 (no-JavaScript
Close, Reopen and gist comments). Stays open for the next wave.

2026-12-19 (wave 12 re-score): 8.38 at f5810dd4 (Claude 8.20, Codex 8.56), two reviewers over 232 states at 1440, 820 and
390 in both themes; no dimension at 9.5. Up 0.29 from wave 11, and tablet and phone up 0.72 to 7.88 after #424 and tickets
139–147. Discussions dropped to 7.50 on a harness artefact (seeded replies with no author). Scores, findings, feature gaps
and the harness are in audit.md; findings both reviewers named are tickets 153–173 (`ready-for-agent`), not fixed here.
Stays open for the next wave.

2026-12-19 (wave 13 re-score): 8.48 at 325751c4 (Claude 8.23, Codex 8.72), two reviewers over 235 states at 1440, 820 and
390 in both themes; no dimension at 9.5. Up 0.10 from wave 12, tablet and phone up 0.14 to 8.02, after tickets 153–173
(#427–#432). Scores, findings, feature gaps and the harness are in audit.md; findings both reviewers named are tickets
174–190 (`ready-for-agent`) in four branches, not fixed here. Stays open for the next wave.

2026-12-19 (wave 14 re-score): 8.35 at 6e11e609 (Claude 8.27, Codex 8.44), two reviewers over 245 states at 1440, 820 and
390 in both themes; no dimension at 9.5. Down 0.13 from wave 13, tablet and phone level at 8.04, after tickets 174–190
(#434–#437); much of the drop is one harness artefact (checks banner over a failed run). Scores, findings, feature gaps
and the harness are in audit.md; findings both reviewers named are tickets 191–221 (`ready-for-agent`) in five
branches, not fixed here. Stays open for the next wave.

2026-12-19 (wave 14 correction): with the four pull request states re-shot on consistent data, wave 14 is 8.41
(Claude 8.29, Codex 8.53), -0.07 from wave 13 rather than -0.13. Tickets 191–221 stand; see audit.md, "Corrected
scores".

2026-12-22 (wave 15 re-score): 8.63 at 0c6768c3 (Claude 8.41, Codex 8.84), two reviewers over 274 states at 1440, 820
and 390 in both themes; no dimension at 9.5. Up 0.22 from wave 14's corrected 8.41, tablet and phone up 0.34 to 8.38,
after tickets 191–221 (#439, #441–#444). Scores, findings, feature gaps and the harness are in audit.md; the findings
are tickets 222–257 (`ready-for-agent`) in five branches, not fixed here. Stays open for the next wave.
