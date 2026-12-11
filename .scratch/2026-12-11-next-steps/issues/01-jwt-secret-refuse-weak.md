# 01: Refuse to start on a known or short JWT secret

Created: 2026-12-11
Category: bug
Status: done

Spec: [spec.md](../spec.md) (Stream 1: lock the doors)

Type: bug · Effort: S · Evidence: verified in code; no token minted live

## Evidence

- `cmd/server/main.go:41-43` only warns, and only when the secret equals `config.DevJWTSecret`
- `docker-compose.yml:31` ships `CZ_AUTH_JWT_SECRET: change-me-in-production`, which does not even trigger the warning
- `internal/middleware/auth.go:73-83` `sessionLive` checks only `sv`, which is 0 on an untouched account; the LFS and registry token keys derive from the same secret (`internal/service/services.go:209,289`)
- `internal/config/config.go:377-379` enforces a minimum length for `security.secret_key` but not for `auth.jwt_secret`

## User impact

Anyone who knows the secret of a compose install that kept the default can sign `{sub:1, sv:0}` and act as the first user, usually the superadmin.

## What to build

- [x] Fail startup when `auth.jwt_secret` is the dev constant, a value shipped in the repo, or under 32 bytes, unless an explicit dev opt-out is set
- [x] `docker-compose.yml` requires the variable (`${CZ_AUTH_JWT_SECRET:?}`) and `docs/deployment.md` says how to generate one
- [x] Config test for each rejected value and for the opt-out

## Comments

Claude, 2026-12-11: `CheckJWTSecret` runs in `cmd/server` only, not in `config.Load`, so `cz-admin` (migrate, backup,
restore) still works on an install that has to fix its secret. The opt-out is `auth.allow_insecure_jwt_secret`, set in
the repo's dev `config.yaml`. Compose uses `${CZ_AUTH_JWT_SECRET:-}` rather than `:?`: `:?` fails every compose
command, `docker compose up -d postgres` for local development and `docker compose down` included, while an empty value
already stops the server at startup.
