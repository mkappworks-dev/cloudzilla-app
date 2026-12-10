# Draft releases are visible to readers

Created: 2026-12-09
Category: bug
Status: done

The releases list, the tag page and the release JSON endpoints don't filter drafts, so anyone who can read the
Repository sees a draft's title and notes. Only its assets are hidden. Found by reading the code while building Phase
16.3, not reproduced. A draft should be visible to writers only.

## Acceptance criteria

- [x] Viewers without write access don't see drafts on the releases list, in the JSON list or on the repository page
- [x] The tag page, `GET /releases/{id}` and its `title` and `body` fragments answer such a viewer as for a missing
      release
- [x] Writers still see drafts on all of these, including on a read-only repository

## Comments

**agent, 2026-12-10** Triaged: reproduced by tests before the fix. "Writer" is `CanWrite`, the rule draft assets already
follow. The git tag a draft creates stays visible through git; that is out of scope.
