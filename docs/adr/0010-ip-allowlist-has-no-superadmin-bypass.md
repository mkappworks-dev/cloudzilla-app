# 10. The IP allowlist has no superadmin bypass

Status: accepted, 2026-12-09

The allowlist is checked before authentication, and a signed-in superadmin is not exempt, because an exemption would let
a stolen session cookie in from any address and keep the sign-in page reachable from everywhere. Lockout is prevented
instead by refusing any change that would block the address making it, and undone with `cz-admin ip-allowlist` on the
server.
