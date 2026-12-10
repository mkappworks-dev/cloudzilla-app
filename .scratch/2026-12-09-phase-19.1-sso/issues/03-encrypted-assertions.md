# Encrypted assertions

Created: 2026-12-09
Category: enhancement
Status: done
Blocked by: 02

PR 2. See [spec.md](../spec.md) and ADR 7.

## Acceptance criteria

- [x] GCM decrypts; CBC only inside a verified signed `Response`; RSA 1.5 and 3DES refused.
- [x] `required` refuses a plain assertion; a plain plus an encrypted one is refused.
- [x] The private key is sealed at rest; metadata publishes the certificate only when encryption is on.
- [x] Verified against Keycloak in Docker. Settings page, mocks and docs updated.

## Comments

Claude, 2026-12-10: checked against Keycloak 26.8.0 in Docker with a real server: AES-256-GCM with `xmlenc11#rsa-oaep`
(SHA-256, MGF1-SHA-256) and AES-128-GCM with `rsa-oaep-mgf1p` sign in; AES-128-CBC with only the assertion signed is
refused and AES-256-CBC in a signed Response signs in; RSA 1.5 is refused; Keycloak's metadata import picks up the
encryption certificate. A key that fails to unwrap is replaced by a random one (implicit rejection), beyond what the spec
asked.
