# Stable download URL for the latest release's assets

Created: 2026-12-09
Category: enhancement
Status: done

`GET /{owner}/{repo}/releases/latest/download/<name>` should serve that asset of the latest release, so an install
script needs no tag.

## Acceptance criteria

- [x] `GET` and `HEAD /{owner}/{repo}/releases/latest/download/<name>` redirect (`302`, uncacheable) to that asset's
      download URL on the latest release, as defined in the Phase 16.3 spec
- [x] Following the redirect serves the file and counts one download
- [x] `404` when there is no latest release or it has no asset of that name; drafts and pre-releases are skipped
- [x] A repo the viewer can't read gives the same `404` as an unknown asset

## Comments

**agent, 2026-12-10** Triaged. A redirect, so access checks, download counting and caching headers stay in one place.
Built with the draft-visibility bug in one PR, at the user's request.
