# 08: Docs and browser end-to-end

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 01, 02, 03, 04, 05, 06, 07

Spec: [../spec.md](../spec.md) (all)

## What to build

- Docs: `access-control.md`, `sso.md`, `configuration.md` (`server.base_url`, both commands), `api-reference.md`, the endpoint matrix, `deployment.md` if it covers changing the address.
- `GLOSSARY.md`: Passkey. An ADR for "no account depends on a passkey", which is why adding one doesn't turn 2FA on.
- `mockups/COVERAGE.md`, the roadmap page's criteria and status.
- The browser run with Chromium's virtual authenticator.

## Files

`docs/`, `GLOSSARY.md`, `mockups/`

## Acceptance criteria

- [ ] The browser run passes against a seeded throwaway server on a scratch database
- [ ] Every changed page and its mock match in light and dark at 1440, 820 and 390
- [ ] Changing `server.base_url` to another hostname on that server leaves password sign-in working and shows the warning
- [ ] Lint, unit and integration tests and `npm run fmt:check` pass
