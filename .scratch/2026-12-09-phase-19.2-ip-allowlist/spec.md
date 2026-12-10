# Phase 19.2: IP allowlist

Created: 2026-12-09
Category: enhancement
Status: done

## Problem

An operator can't restrict the Instance to known networks.

## Decisions

- Table `ip_allowlists` as in the roadmap, migration 145 (re-check after merging main). IPv4 and IPv6; a bare address
  becomes a single-address rule; IPv4-mapped addresses are unmapped; `/0` is refused. No enabled rule: no restriction.
- Client address: `middleware.ClientIP` with `server.trusted_proxies`, as the rate limiter uses.
- Covered: every HTTP request, including web, API, git over HTTP, `/v2`, runners and static assets, checked before rate
  limiting and the setup redirect. Only `/healthz` and `/readyz` are exempt; metrics has its own listener. A refusal is
  `403` with a one-line text body, logged and not audited. No implicit loopback exemption.
- SSH: the same check on the connection's address when a key is offered, for user and deploy keys. There is no PROXY
  protocol support, so behind a TCP proxy SSH sees the proxy; document it.
- Rules are cached about 10 seconds. A database error keeps the last loaded list; if none ever loaded, `503`.
- No superadmin bypass (ADR 6). A change (add, enable, disable, delete) that would leave the requester's address blocked
  is refused.
- `/admin/access-policies`: superadmin only, lists rules and the address the server sees for you. Every change takes the
  password/2FA confirmation and is audited.
- `cz-admin ip-allowlist list | add <cidr> [label] | disable <id> | disable --all`, audited with actor `cz-admin`. It
  skips the self-lockout check.

## Testing

Router tests for allowed, refused, proxied and probe requests; an SSH server test for a refused address; service tests
for the self-lockout rule and the cache; a `cz-admin` command test.

## Out of scope

Per-user or per-organisation rules, deny rules, PROXY protocol.

## Comments

Claude, 2026-12-10: implemented. Beyond the decisions above: a range
can be listed once (unique index on the masked CIDR), labels are capped at 100 characters, and `disable --all` writes
one `admin.ip_allowlist.disable` entry per rule it disables.
