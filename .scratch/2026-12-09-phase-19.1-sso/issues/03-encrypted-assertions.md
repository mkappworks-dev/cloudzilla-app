# Encrypted assertions

Created: 2026-12-09
Category: enhancement
Status: ready-for-agent
Blocked by: 02

PR 2. See [spec.md](../spec.md) and ADR 7.

## Acceptance criteria

- [ ] GCM decrypts; CBC only inside a verified signed `Response`; RSA 1.5 and 3DES refused.
- [ ] `required` refuses a plain assertion; a plain plus an encrypted one is refused.
- [ ] The private key is sealed at rest; metadata publishes the certificate only when encryption is on.
- [ ] Verified against Keycloak in Docker. Settings page, mocks and docs updated.
