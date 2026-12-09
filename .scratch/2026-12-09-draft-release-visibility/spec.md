# Draft releases are visible to readers

Created: 2026-12-09
Category: bug
Status: needs-triage

The releases list, the tag page and the release JSON endpoints don't filter drafts, so anyone who can read the
Repository sees a draft's title and notes. Only its assets are hidden. Found by reading the code while building Phase
16.3, not reproduced. A draft should be visible to writers only.
