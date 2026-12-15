# 05: Follow button and counts on the profile

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: 04

Spec: [../spec.md](../spec.md)

## What to build

- `fragments/follow_button.templ`, modelled on `star_button.templ`: **Follow** (default button), **Following**
  (outline, `aria-pressed`, reads "Unfollow" on hover and focus), and a signed-out link to `/login`. `hx-post` and
  `hx-delete` swap the fragment and update the follower count on the page.
- `pages/user.templ`: remove the "Follow / Share intentionally omitted" comment. Not on your own profile (Edit profile
  and Share stay). Put the button in the header's action slot and "N followers · M following" under the bio, each count
  linking to `?tab=followers` and `?tab=following`.
- The profile handler loads the counts and the viewer's follow state; suspended and unknown users behave as the profile
  does today.
- Mocks: already drawn in the standing mock (see COVERAGE); build to match, and fix the mock only if the build forces a change. Drawn: follow, Following and the counts line into `mockups/profile.html`.

## Acceptance criteria

- [ ] Following and unfollowing from the profile swaps the button and the follower count without a reload (handler test
  on the fragment)
- [ ] No button on your own profile; signed out, it links to `/login`
- [ ] The count links reach the tabs from ticket 06
- [ ] `mockups/profile.html` and the real page checked at 1440, light and dark

