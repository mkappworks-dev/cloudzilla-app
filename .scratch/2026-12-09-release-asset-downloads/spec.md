# Release asset downloads (Phase 16.3)

Created: 2026-12-09
Category: enhancement
Status: done

## Problem

Release assets, their SHA-256 and the JSON `/releases/latest` already ship. What is missing from Phase 16.3 is a download
count per asset and a stable web URL for the latest release.

## Decisions

- `release_assets.download_count` (migration 143). Each `GET` that serves the file adds one, in a single
  `SET download_count = download_count + 1`. `HEAD`, `304` and refusals don't count. Every client counts, bots and
  writers testing a draft and aborted transfers included.
- The count is on the releases list, the release detail page and every JSON asset.
- `GET /{owner}/{repo}/releases/latest` redirects to the latest release's tag page, `404` when there is none.
- "Latest" means the most recently published release that is neither a draft nor a pre-release, for the redirect, the
  JSON endpoint, the badge and the repository page alike. There is no manual "set as latest".
- The releases list sorts by publish date, a draft by its save date.
- The "Mark as latest release" button only clears the pre-release mark, so it reads "Unmark as pre-release".
- The JSON `/releases/latest` answers `500`, not `404`, when the lookup fails.

## Out of scope

`/releases/latest/download/<name>`, hiding drafts from readers, per-day statistics, de-duplication by client, counting source-archive downloads.
