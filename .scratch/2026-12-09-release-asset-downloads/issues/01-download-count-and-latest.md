# Count asset downloads and redirect to the latest release

Created: 2026-12-09
Category: enhancement
Status: done

See [spec](../spec.md).

## Acceptance criteria

- [x] Migration 143 adds `download_count`; `GET` counts, `HEAD` and `304` don't
- [x] Counts show on the releases list and detail pages and in the JSON API
- [x] `/{owner}/{repo}/releases/latest` redirects, `404` without a non-pre-release
- [x] Every "latest" is the most recently published release that is not a draft or pre-release
- [x] The releases list sorts by publish date; the button reads "Unmark as pre-release"
- [x] JSON `/releases/latest` answers `500` on a failed lookup
- [x] Mocks, `docs/ROADMAP.md` and `docs/api-reference.md` match
