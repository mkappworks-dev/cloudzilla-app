# 19. SCIM never links an account by its email or username

Status: accepted, 2026-12-26

## Context

When SCIM is turned on, most people the identity provider sends already have an account here. Their email usually
matches, and linking on it would make the first sync painless. But an email here says who registered it, not whose it
is: an account can exist without ever proving its address, and anyone can register a colleague's username. In the other
direction, whoever can edit a person at the identity provider could type a superadmin's address and take over that
account.

## Decision

- **A match on email or username is refused** with `409` and listed at `/admin/sso`. A superadmin links it, after seeing
  which address was sent and whether the account ever verified it.
- **Only an equal SAML `NameID` is adopted**, since the identity provider already controls that sign-in.
- **A taken username gets no number.** `jo-2` would hide that `jo` is the same person, or somebody else.
- **Linking an account that never proved the address revokes its tokens and keys** unless the superadmin says otherwise,
  so a stranger who registered first is left with nothing.
- **A superadmin's sign-in identity changes only with approval**, so a stolen SCIM token can't reach one.

## Considered options

- **Link when the local address is verified.** It covers the stranger but not the identity provider's side: an address
  typed there would still take over the account that owns it.
- **A setting to link by email.** Every instance would turn it on for the first sync and leave it on.
- **Let each person link their own account.** People who have left never would, and theirs are the accounts SCIM is for.

## Consequences

The first sync of an instance with many accounts needs a superadmin to go through the list; several can be linked at
once. The identity provider shows those people as failed until then, and picks them up on its next attempt. A stolen
token can still move an ordinary provisioned account to another identity, because that is what an update means in SCIM;
it is audited, and the docs say to guard the token like an admin password.
