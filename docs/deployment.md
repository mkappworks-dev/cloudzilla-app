# Deployment

## Building

```bash
make build   # produces dist/cloudzilla (single binary, embedded templates + CSS)
```

The binaries report `git describe --tags --always --dirty` (e.g. `v0.4.0-41-g8ab8c6e4`) as their version in the page
footer and `cz-admin --version`. Override it with `make build VERSION=v0.4.0`.

`make build` also produces `dist/cz-admin`, `dist/cz` and `dist/cz-runner`. `cz-admin` is the operator tool and runs on
the server host. `cz` is the separate remote client that developers run on their own machines, so the server image and
archive leave it out. See [cli](./cli.md).

The server needs no Node.js, npm or Bun at runtime. Set config via `config.yaml` or environment variables.

## Docker

Cloudzilla ships a multi-stage `Dockerfile` and `docker-compose.yml`.

### Image build stages

| Stage     | Base                 | Purpose                                                                                                                                                     |
| --------- | -------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `builder` | `golang:1.27-alpine` | Downloads Tailwind CLI (arch-aware musl build), compiles CSS, builds both Go binaries with `CGO_ENABLED=0 -ldflags="-s -w"`                                 |
| runtime   | `alpine:3.25`        | Copies binaries; installs `ca-certificates tzdata postgresql18-client`; exposes 8080/2222; `HEALTHCHECK` on `/healthz`; runs as `cloudzilla` (UID/GID 1000) |

### Persistent volume (`/data`)

All mutable state lives under `/data` inside the container, mounted as a named Docker volume:

| What             | Path                        |
| ---------------- | --------------------------- |
| Git repositories | `/data/git-repos/`          |
| Uploaded files   | `/data/storage/`            |
| SSH host key     | `/data/cloudzilla_host_key` |

When `storage.backend` is `local`, the default, `/data/storage` holds uploaded files. These are avatars, attachments,
release assets, CI output, packages and LFS objects. Back it up with the database. To keep uploads in S3 or an
S3-compatible bucket instead, set `CZ_STORAGE_BACKEND=s3` and the `CZ_STORAGE_S3_*` variables. See
[storage](./storage.md) for AWS and R2 examples and the backup notes. If the instance already has uploads on disk,
[copy them first](./storage.md#moving-from-local-disk-to-s3) with `cz-admin migrate-storage`.

The image sets only `CZ_STORAGE_LOCAL_ROOT=/data/storage`. Outside compose (`docker run`, Kubernetes), also pass
`CZ_GIT_REPOS_ROOT=/data/git-repos` and `CZ_GIT_SSH_HOST_KEY=/data/cloudzilla_host_key`, as compose does. Without them,
the defaults resolve to `./git-repos` and `./cloudzilla_host_key` under `/app`. The unprivileged user can't write there,
so the server panics at startup with `failed to load/generate host key`.

### Running as a non-root user

The server parses packs, archives and CI YAML from users, so the image doesn't run it as root. It runs it as
`cloudzilla`, UID and GID 1000. `docker exec` and `docker compose run` use the same user, so `cz-admin` writes files the
server can read. UID 1000 must own `/data`. A new named volume copies that ownership from the image. A bind mount needs
`chown -R 1000:1000 <dir>` on the host first.

**Upgrading from a root image.** Older images ran as root, so root owns an existing volume and everything in it, and the
new image can't use them. The server exits at startup with `failed to load/generate host key: ... permission denied`. If
the host key was moved elsewhere, `/readyz` reports `"storage":"fail"` instead and logs that UID 1000 must own
`git.repos_root`. Stop the server and change the owner once:

```bash
docker compose stop cloudzilla
docker compose run --rm --no-deps --user root --entrypoint chown cloudzilla -R 1000:1000 /data
docker compose up -d
```

With `storage.backend: s3`, only `git.repos_root` and the SSH host key need the new owner. To keep a different UID, run
the container with `user: "<uid>:<gid>"` in compose and chown `/data` to that instead.

### PostgreSQL volume (`postgres_data`)

The compose `postgres` service runs `postgres:18-alpine` with `postgres_data` mounted at `/var/lib/postgresql`. The 18+
image keeps its cluster in the versioned subdirectory `18/docker`. Don't mount the volume at `/var/lib/postgresql/data`:
the image refuses to start with a mount there.

Cloudzilla turns Postgres's JIT off on its own connections, because compiling the feed queries takes seconds. `jit=on`
in the DSN keeps it on. Behind a pooler in transaction mode, such as PgBouncer, the setting misses some connections, so
also run `ALTER ROLE cloudzilla SET jit = off`, with the role the pooler connects as.

### Key environment variables (Viper `CZ_` prefix)

```
CZ_DATABASE_DSN=postgres://cloudzilla:cloudzilla@postgres:5432/cloudzilla?sslmode=disable
CZ_GIT_REPOS_ROOT=/data/git-repos
CZ_GIT_SSH_HOST_KEY=/data/cloudzilla_host_key
CZ_STORAGE_LOCAL_ROOT=/data/storage
CZ_AUTH_JWT_SECRET=<strong secret>
CZ_SECURITY_SECRET_KEY=<at least 32 bytes>
CZ_SERVER_PORT=8080
CZ_GIT_SSH_PORT=2222
```

No `config.yaml` file is needed at runtime when env vars are set.

### JWT secret

`CZ_AUTH_JWT_SECRET` signs every session, and the LFS and registry tokens derive their keys from it. Anyone who knows it
can sign in as any user. The server refuses to start in two cases:

- The secret is shorter than 32 bytes.
- The secret is a value published in this repository: the dev default, the old compose file's `change-me-in-production`,
  or one of the docs' examples.

Generate a secret and keep it in `.env` beside `docker-compose.yml`, which Compose reads automatically:

```bash
echo "CZ_AUTH_JWT_SECRET=$(openssl rand -hex 32)" >> .env
```

An install that kept the old default stops at startup with
`auth.jwt_secret is a value published in Cloudzilla's repository`. Set a new secret and start again. Every user must
then sign in again, because the old secret signed their sessions. `auth.allow_insecure_jwt_secret: true` turns the check
off for local development, and the repo's `config.yaml` sets it. Never set it on a server others can reach.

### Docker make targets

```bash
make docker-build   # docker build --build-arg VERSION=$(VERSION) -t cloudzilla-app:latest .
make docker-run     # docker compose up -d
make docker-down    # docker compose down
```

`make docker-build` stamps the image with the same version as `make build`. A plain `docker build` reports `dev` unless
you pass `--build-arg VERSION=<tag>`. Release images carry their tag.

### First-run bootstrap

```bash
make docker-run
docker compose exec cloudzilla /app/cz-admin migrate
```

Instead of the `migrate` command, you can set `CZ_DATABASE_AUTO_MIGRATE=true`, and the server migrates at start. See
[Upgrading](#upgrading).

Then open `http://localhost:8080`. The first request redirects to `/setup`, where you create the superadmin account.

The server generates the SSH host key in the named volume on first boot, so you don't need to run `ssh-keygen`.

## Binary and systemd

### Copy to server

Build with `make build` ([Building](#building)), then copy the two server binaries:

```bash
scp dist/cloudzilla dist/cz-admin user@yourserver:/usr/local/bin/
```

### Create directories and config

```bash
sudo mkdir -p /etc/cloudzilla
sudo mkdir -p /var/lib/cloudzilla/git-repos /var/lib/cloudzilla/storage
```

Write `/etc/cloudzilla/config.yaml` (see [the sample](./configuration.md#production-config)).

### Generate the SSH host key

```bash
ssh-keygen -t ed25519 -f /etc/cloudzilla/ssh_host_key -N ""
```

Keep this key: clients store its fingerprint in `~/.ssh/known_hosts`. Replacing it later causes
`WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED` errors.

### Run migrations

```bash
cz-admin migrate --config /etc/cloudzilla/config.yaml
```

### Create the superadmin account

Open `http://yourdomain.com`. The server redirects you to `/setup`, where you create the superadmin account.

### Run as a systemd service

`/etc/systemd/system/cloudzilla.service`:

```ini
[Unit]
Description=Cloudzilla Git Forge
After=network.target

[Service]
ExecStart=/usr/local/bin/cloudzilla
Restart=on-failure
User=cloudzilla
WorkingDirectory=/etc/cloudzilla

[Install]
WantedBy=multi-user.target
```

The server takes no `--config` flag. It reads `config.yaml` from its working directory.

```bash
sudo useradd --system --no-create-home cloudzilla
sudo chown -R cloudzilla:cloudzilla /var/lib/cloudzilla /etc/cloudzilla
sudo systemctl daemon-reload
sudo systemctl enable --now cloudzilla
```

### Reverse proxy

Run Nginx or Caddy in front of Cloudzilla on port 443. Example Caddy config:

```
yourdomain.com {
    reverse_proxy localhost:8080
}
```

See [Behind a reverse proxy](#behind-a-reverse-proxy) for `server.trusted_proxies`. SSH Git traffic (port 2222) doesn't
go through the reverse proxy. If you need it, open that port in your firewall.

## Operations

### Health checks

Two unauthenticated endpoints on the main HTTP port answer probes. The server answers them ahead of all middleware. They
write no request log line, set no cookie, skip the `/setup` redirect and count against no rate limit. Both accept `GET`
and `HEAD`, and send `Cache-Control: no-store`.

| Endpoint   | Answers                                                                                         | Use it for                                               |
| ---------- | ----------------------------------------------------------------------------------------------- | -------------------------------------------------------- |
| `/healthz` | Liveness: `200 ok` whenever the process serves HTTP. Touches neither the database nor the disk. | Docker `HEALTHCHECK`, Kubernetes `livenessProbe`         |
| `/readyz`  | Readiness: `200` when every check passes, otherwise `503`.                                      | Load-balancer health checks, Kubernetes `readinessProbe` |

`/readyz` returns JSON such as `{"status":"fail","checks":{"database":"ok","migrations":"fail","storage":"ok"}}`. Each
check is `ok`, `fail` or `skipped`, and all of them share a 3-second deadline:

- `database`: the server can ping Postgres.
- `migrations`: every migration embedded in the binary is recorded in `schema_migrations`. Unless
  `database.auto_migrate` is on, the server never migrates. This check then fails after an upgrade until you run
  `cz-admin migrate`. It's `skipped` while the database check fails.
- `storage`: a temporary `.readyz-*` file can be created, written and removed in `git.repos_root`. This catches a
  missing volume, a read-only mount and wrong ownership, but not a full disk.

Give a Kubernetes `readinessProbe` a `timeoutSeconds` of at least 4. With the default of 1, a slow database causes a
probe timeout instead of a 503.

The body never says why a check failed. The server logs the cause at `WARN` with `msg="readiness check failed"`.
Readiness doesn't depend on setup having completed, on the SSH listener, or on SMTP or OAuth.

The image's `HEALTHCHECK` probes `/healthz`, not `/readyz`. Orchestrators restart unhealthy containers, and a restart
fixes neither a database outage nor a pending migration. On first boot, readiness also fails by design until you run
`cz-admin migrate`.

The `HEALTHCHECK` requests `http://127.0.0.1:${CZ_SERVER_PORT:-8080}/healthz` with any proxy disabled. It reads the port
only from the `CZ_SERVER_PORT` environment variable, not from `config.yaml`. It also needs `server.host` to accept
loopback connections, which the default `0.0.0.0` does. Check it with
`docker inspect --format '{{.State.Health.Status}}' <container>`.

### Metrics

Cloudzilla exposes Prometheus metrics on a separate listener, off by default. Set `metrics.listen_addr`
(`CZ_METRICS_LISTEN_ADDR`) to start it. It serves only `GET /metrics`. The main port never serves metrics: there,
`/metrics` is an ordinary `/{owner}` path.

**The metrics port has no authentication. Don't publish it, and don't proxy it.** Bind it to loopback
(`127.0.0.1:9090`), or to a private network that only Prometheus can reach. Metric labels carry route patterns, never
user or repository names.

Under Docker Compose, set the address and leave the port out of `ports:`. Prometheus on the same Compose network reaches
it as `cloudzilla:9090`:

```yaml
cloudzilla:
  ports:
    - "8080:8080"
    - "2222:2222"
    # no "9090:9090" here
  environment:
    CZ_METRICS_LISTEN_ADDR: ":9090"
```

A Prometheus `scrape_config`:

```yaml
scrape_configs:
  - job_name: cloudzilla
    static_configs:
      - targets: ["cloudzilla:9090"]
```

| Metric                                     | Type      | Labels                                                                                           | Meaning                                                                                                                                                      |
| ------------------------------------------ | --------- | ------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `cloudzilla_build_info`                    | gauge     | `version`                                                                                        | Always 1                                                                                                                                                     |
| `cloudzilla_http_requests_total`           | counter   | `method`, `route`, `code`                                                                        | Requests by chi route pattern (`unmatched` when routing found none); a method outside the standard verbs is `other`. `/healthz` and `/readyz` aren't counted |
| `cloudzilla_http_request_duration_seconds` | histogram | `method`, `route`                                                                                | Request duration, buckets from 5 ms to 60 s                                                                                                                  |
| `cloudzilla_http_requests_in_flight`       | gauge     |                                                                                                  | Requests being served                                                                                                                                        |
| `cloudzilla_git_operations_total`          | counter   | `transport` (`http`, `ssh`), `service` (`upload-pack`, `receive-pack`), `result` (`ok`, `error`) | Transport exchanges. One HTTP fetch can take several `upload-pack` POSTs, so this isn't a count of fetches                                                   |
| `cloudzilla_git_bytes_total`               | counter   | `transport`, `service`                                                                           | Bytes received (`receive-pack`) or sent (`upload-pack`)                                                                                                      |
| `cloudzilla_import_jobs`                   | gauge     | `state` (`queued`, `running`)                                                                    | Imports this process holds, read at scrape time. A `waiting` one counts as `queued`                                                                          |
| `cloudzilla_imports_total`                 | counter   | `result` (`succeeded`, `failed`, `cancelled`)                                                    | Finished imports. A paused one isn't finished                                                                                                                |
| `cloudzilla_webhook_deliveries_total`      | counter   | `attempt` (`first`, `retry`), `result` (`success`, `failure`)                                    | Delivery attempts; a non-2xx response is a failure                                                                                                           |
| `cloudzilla_email_digests_total`           | counter   | `result` (`sent`, `error`)                                                                       | Notification digests; an error is a failed send or a failed lookup before one                                                                                |
| `cloudzilla_webhook_retries_due`           | gauge     |                                                                                                  | Deliveries due for retry at the last 60-second retry tick                                                                                                    |
| `go_sql_*`                                 | various   | `db_name="cloudzilla"`                                                                           | Connection pool: open, in-use and idle connections, wait count and wait time                                                                                 |
| `go_*`, `process_*`                        | various   |                                                                                                  | Go runtime and process stats (`process_*` on Linux only)                                                                                                     |

### Backup and restore

`cz-admin backup` writes one uncompressed tar, and `cz-admin restore` rebuilds an empty instance from it. The tar holds:

- the database (`pg_dump --format=custom`)
- every repository under `git.repos_root`
- when `storage.backend` is `local`, the local storage root (avatars, attachments, release assets)
- the SSH host key

Both commands run `pg_dump` / `pg_restore` from `PATH`. The Docker image includes `postgresql18-client`. On a binary
install, add your OS's client package. Its major version must be at least the server's. When the client is missing or
older, `backup` fails and names the version needed. `--pg-dump` and `--pg-restore` point at a specific binary.

**The archive holds password hashes, webhook and TOTP secrets, every private repository and the SSH host key's private
half.** Store it encrypted and with mode 0600. The command creates the file with that mode.

What a backup doesn't cover:

- **Configuration.** Keep `config.yaml` and your `CZ_*` variables yourself. Restore with the same `auth.jwt_secret`, or
  everyone is signed out. Restore with the same `security.secret_key`, or stored credentials such as mirror tokens
  become unreadable.
- **Later deletions.** Restoring brings back every issue, pull request and discussion [deleted](./deleting.md) since the
  backup. Delete them again.
- **An S3 bucket.** With `storage.backend: s3`, `backup` doesn't copy the bucket. The manifest records its name, and
  `restore` prints a warning. Use bucket versioning or replication.
- **The names for [code navigation](./code-navigation.md).** The server reads them from Git again when somebody looks
  one up.

#### Hot backup

The server can keep running. `pg_dump` takes one consistent snapshot first. Then the command copies each repository,
refs first (`HEAD`, `config`, `packed-refs`, `refs/`) and objects second. Git writes objects before it moves a ref, so
every ref in the copy resolves. So does every commit the database names, even when a push arrives during the copy.
**Don't run `cz-admin gc` while a backup runs:** it could prune an object the copy still needs.

A repository created, renamed, transferred or deleted during the copy can disagree with its database row. `restore`
lists those as warnings. For a copy that is consistent by construction, stop the server first:

```bash
docker compose stop cloudzilla
docker compose run --rm -T --no-deps --entrypoint /app/cz-admin cloudzilla backup --output - \
  | zstd -q -o "/backups/cloudzilla-$(date +%F).tar.zst"
docker compose start cloudzilla
```

#### Nightly backup

`--output -` writes the archive to stdout. You can then compress and encrypt it outside the container, without writing
it to a volume. This crontab line keeps one archive per day:

```cron
0 3 * * * umask 077; cd /srv/cloudzilla && docker compose exec -T cloudzilla /app/cz-admin backup --output - | zstd -q | age -r age1yourpublickey... -o /backups/cloudzilla-$(date +\%F).tar.zst.age
```

The summary prints to stderr. Test a restore from your newest archive regularly. Until you do, you don't know that the
backup works.

#### Restore runbook

Restore only runs into a new, empty database and an empty (or missing) `git.repos_root`. It checks the whole archive
first and refuses, writing nothing, when:

- the database already has a `schema_migrations` table or any other table;
- `git.repos_root` is not empty;
- the archive's format version is unknown, an entry is a symlink, device or hard link, or an entry path is absolute or
  contains `..`;
- the backup holds a migration this binary doesn't have (restore with the release that took it, or a newer one);
- a different SSH host key is already in place (the server generates one on first boot). Remove it, or pass
  `--replace-host-key`.

1. Start a fresh Postgres 18 with an empty volume, and leave the Cloudzilla volume empty too. Don't start the
   `cloudzilla` service yet: its first boot would create a host key.
2. Set the same `auth.jwt_secret` and `security.secret_key` as the old instance.
3. Restore:

   ```bash
   docker compose up -d --wait postgres
   age -d -i key.txt /backups/cloudzilla-2026-10-08.tar.zst.age | zstd -dc \
     | docker compose run --rm -T --no-deps --entrypoint /app/cz-admin cloudzilla restore --input -
   ```

4. Read the report. Warnings name repository rows without a directory, and directories without a row. `restore` applies
   migrations newer than the backup, so a backup from an older release restores into a newer one.
5. Start the server with `docker compose up -d`.

If extraction or migration fails after the database was restored, the error says so. Drop the database, empty the
volumes and start again from step 1.

### Behind a reverse proxy

Set `server.trusted_proxies` (`CZ_SERVER_TRUSTED_PROXIES`) to the proxy's IP or CIDR, e.g.
`CZ_SERVER_TRUSTED_PROXIES=172.16.0.0/12` for a Docker network. Without this setting, audit-log IPs and the per-IP rate
limits see only the proxy's address, so every client shares one budget.

Cloudzilla ignores `X-Forwarded-For` from any other peer, because clients can forge it. A trusted proxy must write bare
IP addresses into `X-Forwarded-For`. Cloudzilla reads the header right to left and stops at a hop written as `ip:port`
or `[v6]`, so those clients share the proxy's budget.

Each of these routes has its own budget per client IP:

- **Account creation**: 10 attempts per 15 minutes on `/register`, `/register/complete/{token}` and `/invite/{token}`.
- **Password login**: 30 attempts per 15 minutes on `/login`, `/api/v1/auth/login` and `/auth/ldap`.

The password reset pages have their own limits ([access-control](./access-control.md#resetting-a-forgotten-password)).
The four passkey sign-in routes share one budget of 60 requests, and one sign-in takes two. All these limits count an
IPv6 client per /64.

The global [rate limits](./configuration.md#rate-limits) count anonymous requests per client IP the same way. Without
`server.trusted_proxies`, all anonymous visitors behind the proxy share one budget. When a request carries
`X-Forwarded-For` from a peer that isn't trusted, Cloudzilla logs one warning naming the peer.

The [IP allowlist](./access-control.md#ip-allowlist) matches the same client address. If the proxy isn't trusted, every
request looks like the proxy's, and a rule for your users' network refuses them all. SSH has no PROXY protocol support,
so behind a TCP proxy it sees the proxy's address. Allow the proxy's address or expose SSH directly.

Every response carries these headers:

- `X-Frame-Options: DENY`
- `Content-Security-Policy: frame-ancestors 'none'` (handlers that serve uploaded content replace it with a sandbox
  policy)
- `X-Content-Type-Options: nosniff`
- `Referrer-Policy: strict-origin-when-cross-origin`

When `server.base_url` is `https`, responses also send `Strict-Transport-Security: max-age=31536000`, and cookies get
`Secure` (`auth.cookie_secure: auto`). A proxy that adds its own copies of any of these headers,
`Strict-Transport-Security` included, should drop them or match these values.

Set `base_url` to the public https URL even when the proxy talks plain http to Cloudzilla. Its hostname also decides
where [passkeys](./configuration.md#passkeys-and-the-base-url) work, so changing it later stops the existing ones from
working.

### Several instances

Rate-limit counts live in each process. Behind a round-robin load balancer, N instances allow up to N times each budget.

**[Private branches](./private-branches.md) need a single server process.** The lock that keeps a push and **Make
private** apart is in the memory of one process. With several, a push during **Make private** can leave its commits
visible.

[Code navigation](./code-navigation.md) also keeps its list of a commit's files in each process, for up to 10 minutes.
After a pull request is deleted, lookups on the other instances can miss symbols until their lists expire.

Background jobs run on every instance. Jobs that must happen once make sure of it: the notification digest claims each
user's slot in the database, and migrations take an advisory lock. The repo purge and the retention sweep are safe to
run twice.

On `SIGTERM` the server stops its background jobs, then drains HTTP and SSH. It then waits up to 15 seconds for work
that is still running before it closes the database. That work is the background jobs, and what follows a request, such
as Runs, webhooks, notifications and email.

A full shutdown can take about 65 seconds, but Docker kills a container after 10 and Kubernetes after 30. The compose
file sets `stop_grace_period: 70s`. Elsewhere, pass `--stop-timeout 70` to `docker run`, or set
`terminationGracePeriodSeconds: 70`.

### Upgrading

Each release may add migrations. Apply them before the new version serves, while no server of the old version runs:

1. Make a [backup](#backup-and-restore).
2. Stop every server.
3. Run `cz-admin migrate` with the new binary.
4. Start the new servers.

With `database.auto_migrate` (`CZ_DATABASE_AUTO_MIGRATE=true`) you can skip step 3. Every server start then applies
pending migrations before it serves. A failed migration stops the server with the error in its log.

A new server on a database without its migrations answers `503` on `/readyz`, and sign-in and repository pages fail.

Both ways take a Postgres advisory lock for the run, so each migration is applied once. This holds when several
instances start at once, or when an operator runs `cz-admin migrate` while a server starts. The others wait, then find
nothing pending. Each migration and its `schema_migrations` row commit in one transaction. A crash during a run leaves
neither behind, and the next run retries the migration. A starting instance doesn't listen until its run ends, so a long
migration holds it back.

**To 0.14.0:**

- Migrations `218_event_subjects` and `219_deleted_conversations` go through the stored activity and webhook deliveries.
  On a database with 1,000,000 comments, the first took over two minutes and the second 9 seconds. The time grows with
  the number of comments.
- Secret scans of long histories that stopped at a limit run again, in the background. They can take hours and open new
  alerts. See [Backfill](./secret-scanning.md#backfill).
- One file in a push, an import, a pull mirror's sync or a fetched CI action may be 100 MiB at most, unpacked. Files
  already stored stay. Raise the limit with `git.max_object_bytes`, or use [Git LFS](./git-lfs.md) for larger files.
- Imports, pull mirror syncs and fork syncs are now checked against the owner's
  [storage quota](./configuration.md#quotas) and fail if they don't fit. A mirror whose owner is over the quota stops
  updating and keeps its last copy. Raise the quota of such owners before you update.
- The objects of one push may take 4 times `git.max_object_bytes` or 100 times its pack's size once stored, whichever is
  more. Ask users to push a history over this limit in smaller parts. See [Stored size](./git-transport.md#thin-packs).
- Behind PgBouncer in transaction mode, turn JIT off for the database role
  ([PostgreSQL volume](#postgresql-volume-postgres_data)).

Since 0.14.0, `smtp.tls: true` requires an encrypted connection to the mail server. If yours can't encrypt, the instance
stops sending email, including password reset links, until you fix the mail server or set `smtp.tls` to `false`. See
[Email](./configuration.md#email-smtp).

`healthz` and `readyz` are reserved owner names, because `/healthz` and `/readyz` are the health-check endpoints. An
existing user or organization with either name keeps its repositories at `/{owner}/{repo}`. Its profile page at
`/{owner}` can't be reached, because the health check answers there. Find them with:

```sql
SELECT id, username FROM users WHERE lower(username) IN ('healthz', 'readyz');
SELECT id, name FROM organizations WHERE lower(name) IN ('healthz', 'readyz');
```

Migration `082_users_email_case_insensitive` refuses to run while two accounts have emails that differ only by case. Its
error names their user IDs. Change or merge those accounts, then run `cz-admin migrate` again.

The server checks the owner-name rule (see [access-control](./access-control.md)) when a name is created or changed. It
never checks a stored name, so older names may fail the rule:

- An owner whose name fails `service.ValidateName` can't create, fork or receive repositories.
- If the name also isn't a single safe path segment, the web, the API, SSH and Git smart-HTTP refuse that owner's
  repositories. Such a name contains `/`, `\`, `*`, `?`, `[` or `]`, or equals `.` or `..`.

List every name that fails the owner-name rule with:

```sql
SELECT id, username FROM users WHERE username !~ '^[A-Za-z0-9][A-Za-z0-9_-]{0,38}$';
SELECT id, name FROM organizations WHERE name !~ '^[A-Za-z0-9][A-Za-z0-9_-]{0,38}$';
```

A superadmin renames such a user from `/admin/users/{username}`, and an owner renames an organization in its settings.
Both move the directory and leave a redirect ([username-rename](./username-rename.md),
[organizations](./organizations.md#rename)).

The server doesn't check stored names against the shared, case-insensitive owner namespace either, so owners from before
it may already collide. Two kinds of owner share one directory under `git.repos_root`, so their repositories alias each
other:

- a user and an organization with the same name
- on a case-insensitive filesystem (the default on macOS and Windows), owners whose names differ only by case

List them with:

```sql
-- a user and an organization with the same name, ignoring case
SELECT u.id AS user_id, u.username, o.id AS org_id, o.name AS org_name
FROM users u JOIN organizations o ON lower(u.username) = lower(o.name);
-- usernames that differ only by case
SELECT lower(username) AS name, array_agg(id ORDER BY id) AS user_ids
FROM users GROUP BY lower(username) HAVING count(*) > 1;
-- organization names that differ only by case
SELECT lower(name) AS name, array_agg(id ORDER BY id) AS org_ids
FROM organizations GROUP BY lower(name) HAVING count(*) > 1;
```

Don't use the rename pages here: a rename moves the whole directory, including the other owner's repositories. For each
row the queries return:

1. Rename all but one owner in the database, and update `repositories.owner_name` to match.
2. Move only the renamed owner's repository directories into its new directory. These are `<name>.git`,
   `<name>.wiki.git` and their `.deleted.` copies. The old directory also holds the other owner's repositories.
