# Configuration & CLI Reference

Cloudzilla is configured via a YAML config file, environment variables, or a combination of both. Environment variables
always override config file values.

---

## Configuration Reference

| Key                                    | Default                                      | Env Override                              | Description                                                                                                                                                           |
| -------------------------------------- | -------------------------------------------- | ----------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `server.port`                          | `8080`                                       | `CZ_SERVER_PORT`                          | HTTP listen port                                                                                                                                                      |
| `server.host`                          | `0.0.0.0`                                    | `CZ_SERVER_HOST`                          | HTTP listen address                                                                                                                                                   |
| `server.base_url`                      | `http://localhost:8080`                      | `CZ_SERVER_BASE_URL`                      | Public base URL (used for CORS, OAuth, emails, noreply commit addresses, passkeys); must be an absolute http(s) URL. An https one turns on HSTS and `Secure` cookies  |
| `server.read_timeout`                  | `15s`                                        | `CZ_SERVER_READ_TIMEOUT`                  | HTTP read timeout; git transfers and large downloads lift it ([git-transport](./git-transport.md#timeouts))                                                           |
| `server.write_timeout`                 | `15s`                                        | `CZ_SERVER_WRITE_TIMEOUT`                 | HTTP write timeout; git transfers and large downloads lift it ([git-transport](./git-transport.md#timeouts))                                                          |
| `server.trusted_proxies`               | _(empty)_                                    | `CZ_SERVER_TRUSTED_PROXIES`               | Comma-separated reverse-proxy IPs/CIDRs whose `X-Forwarded-For` is believed                                                                                           |
| `database.dsn`                         | `postgres://cloudzilla:cloudzilla@...`       | `CZ_DATABASE_DSN`                         | PostgreSQL connection string                                                                                                                                          |
| `database.max_open_conns`              | `10`                                         | `CZ_DATABASE_MAX_OPEN_CONNS`              | Max open DB connections                                                                                                                                               |
| `database.max_idle_conns`              | `5`                                          | `CZ_DATABASE_MAX_IDLE_CONNS`              | Max idle DB connections                                                                                                                                               |
| `database.auto_migrate`                | `false`                                      | `CZ_DATABASE_AUTO_MIGRATE`                | Apply pending migrations at server start, under the same lock as `cz-admin migrate`; see [deployment](./deployment.md#upgrading)                                      |
| `auth.jwt_secret`                      | `dev-only-do-not-use-in-production-...`      | `CZ_AUTH_JWT_SECRET`                      | JWT signing secret. The server refuses one under 32 bytes or published in this repo; see [JWT secret](./deployment.md#jwt-secret)                                     |
| `auth.allow_insecure_jwt_secret`       | `false`                                      | `CZ_AUTH_ALLOW_INSECURE_JWT_SECRET`       | Start on a short or published `jwt_secret`. Local development only                                                                                                    |
| `auth.jwt_expiry`                      | `24h`                                        | `CZ_AUTH_JWT_EXPIRY`                      | JWT token lifetime                                                                                                                                                    |
| `auth.cookie_name`                     | `cz_token`                                   | `CZ_AUTH_COOKIE_NAME`                     | httpOnly cookie name                                                                                                                                                  |
| `auth.cookie_secure`                   | `auto`                                       | `CZ_AUTH_COOKIE_SECURE`                   | Set `Secure` on cookies: `auto` (when `server.base_url` is https), `true` or `false`                                                                                  |
| `auth.admin_mode_ttl`                  | `1h`                                         | `CZ_AUTH_ADMIN_MODE_TTL`                  | How long a superadmin's [admin mode](./access-control.md#admin-mode) lasts once entered                                                                               |
| `git.repos_root`                       | `./git-repos`                                | `CZ_GIT_REPOS_ROOT`                       | Bare git repo storage path                                                                                                                                            |
| `git.ssh_port`                         | `2222`                                       | `CZ_GIT_SSH_PORT`                         | SSH server port for git operations                                                                                                                                    |
| `git.ssh_host_key`                     | `./cloudzilla_host_key`                      | `CZ_GIT_SSH_HOST_KEY`                     | SSH host key file (auto-generated if missing; the Docker image can't write the default, so set `/data/cloudzilla_host_key`)                                           |
| `git.max_pack_bytes`                   | `2147483648` (2 GiB)                         | `CZ_GIT_MAX_PACK_BYTES`                   | Cap on a pushed or imported pack after decompression (`0` = no cap); see [git-transport](./git-transport.md)                                                          |
| `git.ssh_max_session`                  | `2h`                                         | `CZ_GIT_SSH_MAX_SESSION`                  | Absolute lifetime of an SSH connection (`0` disables)                                                                                                                 |
| `oauth.google_client_id`               | `""`                                         | `CZ_OAUTH_GOOGLE_CLIENT_ID`               | Google OAuth client ID (Google sign-in is off unless the ID and the secret are both set)                                                                              |
| `oauth.google_client_secret`           | `""`                                         | `CZ_OAUTH_GOOGLE_CLIENT_SECRET`           | Google OAuth client secret                                                                                                                                            |
| `oauth.google_redirect_url`            | `http://localhost:8080/auth/google/callback` | `CZ_OAUTH_GOOGLE_REDIRECT_URL`            | OAuth redirect URI (must match Google Console)                                                                                                                        |
| `smtp.host`                            | `""`                                         | `CZ_SMTP_HOST`                            | SMTP server host (empty = email disabled). Also enables email-verified signup, email verification and password reset emails.                                          |
| `smtp.port`                            | `587`                                        | `CZ_SMTP_PORT`                            | SMTP server port                                                                                                                                                      |
| `smtp.username`                        | `""`                                         | `CZ_SMTP_USERNAME`                        | SMTP username                                                                                                                                                         |
| `smtp.password`                        | `""`                                         | `CZ_SMTP_PASSWORD`                        | SMTP password                                                                                                                                                         |
| `smtp.from`                            | `noreply@localhost`                          | `CZ_SMTP_FROM`                            | From address for outgoing email                                                                                                                                       |
| `smtp.tls`                             | `false`                                      | `CZ_SMTP_TLS`                             | Use TLS for SMTP connection                                                                                                                                           |
| `import.allow_local_networks`          | `false`                                      | `CZ_IMPORT_ALLOW_LOCAL_NETWORKS`          | Let repository imports reach loopback, private and link-local addresses                                                                                               |
| `import.timeout`                       | `30m`                                        | `CZ_IMPORT_TIMEOUT`                       | Time limit for the check and the clone of one repository import                                                                                                       |
| `import.metadata_timeout`              | `24h`                                        | `CZ_IMPORT_METADATA_TIMEOUT`              | Time limit for the issues, pull requests, wiki, releases and packages of one import, waits included (`0` = none); see [repo-import](./repo-import.md)                 |
| `import.max_records`                   | `200000`                                     | `CZ_IMPORT_MAX_RECORDS`                   | Most records one import reads from the source (`0` = no limit)                                                                                                        |
| `import.max_package_bytes`             | `53687091200` (50 GiB)                       | `CZ_IMPORT_MAX_PACKAGE_BYTES`             | What the packages of a repository may hold while an import adds to them (`0` = no limit); see [repo-import](./repo-import.md#packages)                                |
| `webhook.allow_local_networks`         | `false`                                      | `CZ_WEBHOOK_ALLOW_LOCAL_NETWORKS`         | Let webhooks be created for and delivered to loopback, private and link-local addresses                                                                               |
| `rate_limit.enabled`                   | `true`                                       | `CZ_RATE_LIMIT_ENABLED`                   | Rate-limit every request that isn't a static asset; see [Rate limits](#rate-limits)                                                                                   |
| `rate_limit.window`                    | `1h`                                         | `CZ_RATE_LIMIT_WINDOW`                    | Length of the window each budget covers                                                                                                                               |
| `rate_limit.core.authenticated`        | `5000`                                       | `CZ_RATE_LIMIT_CORE_AUTHENTICATED`        | Pages and `/api/*` per signed-in bucket                                                                                                                               |
| `rate_limit.core.anonymous`            | `1000`                                       | `CZ_RATE_LIMIT_CORE_ANONYMOUS`            | Pages and `/api/*` per client IP                                                                                                                                      |
| `rate_limit.git.authenticated`         | `1000`                                       | `CZ_RATE_LIMIT_GIT_AUTHENTICATED`         | Git-over-HTTP requests per signed-in bucket                                                                                                                           |
| `rate_limit.git.anonymous`             | `200`                                        | `CZ_RATE_LIMIT_GIT_ANONYMOUS`             | Git-over-HTTP requests per client IP                                                                                                                                  |
| `rate_limit.archive.authenticated`     | `100`                                        | `CZ_RATE_LIMIT_ARCHIVE_AUTHENTICATED`     | Archive downloads per signed-in bucket                                                                                                                                |
| `rate_limit.archive.anonymous`         | `20`                                         | `CZ_RATE_LIMIT_ARCHIVE_ANONYMOUS`         | Archive downloads per client IP                                                                                                                                       |
| `rate_limit.search.authenticated`      | `600`                                        | `CZ_RATE_LIMIT_SEARCH_AUTHENTICATED`      | Searches per signed-in bucket                                                                                                                                         |
| `rate_limit.search.anonymous`          | `60`                                         | `CZ_RATE_LIMIT_SEARCH_ANONYMOUS`          | Searches per client IP                                                                                                                                                |
| `rate_limit.registry.authenticated`    | `20000`                                      | `CZ_RATE_LIMIT_REGISTRY_AUTHENTICATED`    | Container registry (`/v2/*`) requests per signed-in bucket, keyed on the registry token's user; `/v2/token` counts as `core`                                          |
| `rate_limit.registry.anonymous`        | `2000`                                       | `CZ_RATE_LIMIT_REGISTRY_ANONYMOUS`        | Container registry requests per client IP                                                                                                                             |
| `rate_limit.lfs.authenticated`         | `20000`                                      | `CZ_RATE_LIMIT_LFS_AUTHENTICATED`         | Git LFS requests per signed-in bucket                                                                                                                                 |
| `rate_limit.lfs.anonymous`             | `2000`                                       | `CZ_RATE_LIMIT_LFS_ANONYMOUS`             | Git LFS requests per client IP                                                                                                                                        |
| `rate_limit.scim.authenticated`        | `50000`                                      | `CZ_RATE_LIMIT_SCIM_AUTHENTICATED`        | [SCIM](./sso.md#scim) requests per SCIM token; a first sync makes a few per person                                                                                    |
| `rate_limit.scim.anonymous`            | `200`                                        | `CZ_RATE_LIMIT_SCIM_ANONYMOUS`            | SCIM requests without a valid token, per client IP                                                                                                                    |
| `lfs.enabled`                          | `true`                                       | `CZ_LFS_ENABLED`                          | Serve [Git LFS](./git-lfs.md); `false` makes its endpoints `404`                                                                                                      |
| `lfs.max_object_bytes`                 | `5368709120`                                 | `CZ_LFS_MAX_OBJECT_BYTES`                 | Largest LFS object (5 GiB, the most one S3 put takes)                                                                                                                 |
| `lfs.verify_pointers_on_push`          | `true`                                       | `CZ_LFS_VERIFY_POINTERS_ON_PUSH`          | Refuse a push whose new LFS pointers name objects the repository doesn't link (see [git-lfs](./git-lfs.md#push-integrity))                                            |
| `lfs.push_check_max_blobs`             | `10000`                                      | `CZ_LFS_PUSH_CHECK_MAX_BLOBS`             | Small blobs the push check reads per push before letting the rest through unchecked; `0` reads them all (see [git-lfs](./git-lfs.md#push-integrity))                  |
| `lfs.prune_unreferenced`               | `false`                                      | `CZ_LFS_PRUNE_UNREFERENCED`               | Let the daily sweep unlink LFS objects no ref's history points to; the same as `cz-admin lfs prune`                                                                   |
| `lfs.gc_grace`                         | `24h`                                        | `CZ_LFS_GC_GRACE`                         | How long an LFS object no repository links is kept                                                                                                                    |
| `quota.user.repos`                     | `0`                                          | `CZ_QUOTA_USER_REPOS`                     | Live repositories each user may own. `0` is unlimited; see [Quotas](#quotas)                                                                                          |
| `quota.user.storage_bytes`             | `0`                                          | `CZ_QUOTA_USER_STORAGE_BYTES`             | Disk, in bytes, each user's repositories and wikis may use together                                                                                                   |
| `quota.org.repos`                      | `0`                                          | `CZ_QUOTA_ORG_REPOS`                      | Live repositories each organization may own                                                                                                                           |
| `quota.org.storage_bytes`              | `0`                                          | `CZ_QUOTA_ORG_STORAGE_BYTES`              | Disk, in bytes, each organization's repositories and wikis may use together                                                                                           |
| `quota.user.package_bytes`             | `0`                                          | `CZ_QUOTA_USER_PACKAGE_BYTES`             | Bytes of packages (container blobs and generic files) under each user's name. Separate from `storage_bytes`; see [Quotas](#quotas)                                    |
| `quota.org.package_bytes`              | `0`                                          | `CZ_QUOTA_ORG_PACKAGE_BYTES`              | The same for each organization                                                                                                                                        |
| `quota.user.lfs_bytes`                 | `0`                                          | `CZ_QUOTA_USER_LFS_BYTES`                 | Bytes of LFS objects each user's repositories link, each object once                                                                                                  |
| `quota.org.lfs_bytes`                  | `0`                                          | `CZ_QUOTA_ORG_LFS_BYTES`                  | The same for each organization                                                                                                                                        |
| `storage.backend`                      | `local`                                      | `CZ_STORAGE_BACKEND`                      | Where uploaded files such as avatars go: `local` or `s3`. See [storage](./storage.md)                                                                                 |
| `storage.local.root`                   | `./storage`                                  | `CZ_STORAGE_LOCAL_ROOT`                   | Directory for the `local` backend                                                                                                                                     |
| `storage.s3.endpoint`                  | `""` (AWS)                                   | `CZ_STORAGE_S3_ENDPOINT`                  | Endpoint URL of an S3-compatible server (R2, B2, Garage, versitygw)                                                                                                   |
| `storage.s3.region`                    | `us-east-1`                                  | `CZ_STORAGE_S3_REGION`                    | Bucket region (`auto` for R2)                                                                                                                                         |
| `storage.s3.bucket`                    | `""`                                         | `CZ_STORAGE_S3_BUCKET`                    | Bucket name; required for `s3`                                                                                                                                        |
| `storage.s3.access_key_id`             | `""`                                         | `CZ_STORAGE_S3_ACCESS_KEY_ID`             | Static key; empty uses the AWS default credential chain                                                                                                               |
| `storage.s3.secret_access_key`         | `""`                                         | `CZ_STORAGE_S3_SECRET_ACCESS_KEY`         | Static secret; set with `access_key_id` or not at all                                                                                                                 |
| `storage.s3.path_style`                | `false`                                      | `CZ_STORAGE_S3_PATH_STYLE`                | Path-style URLs, needed by most self-hosted S3 servers                                                                                                                |
| `storage.s3.prefix`                    | `""`                                         | `CZ_STORAGE_S3_PREFIX`                    | Key prefix, so several instances can share a bucket                                                                                                                   |
| `mirror.enabled`                       | `true`                                       | `CZ_MIRROR_ENABLED`                       | Sync pull and push mirrors and offer mirror options. When off, existing pull mirrors stay read-only                                                                   |
| `mirror.allow_local_networks`          | `false`                                      | `CZ_MIRROR_ALLOW_LOCAL_NETWORKS`          | Let pull and push mirrors reach loopback, private and link-local addresses                                                                                            |
| `mirror.min_interval`                  | `10m`                                        | `CZ_MIRROR_MIN_INTERVAL`                  | Shortest sync interval a mirror may use                                                                                                                               |
| `mirror.default_interval`              | `8h`                                         | `CZ_MIRROR_DEFAULT_INTERVAL`              | Sync interval for new mirrors, pull and push (at most `720h`)                                                                                                         |
| `mirror.max_concurrent`                | `3`                                          | `CZ_MIRROR_MAX_CONCURRENT`                | Syncs running at once on each server instance, for pull mirrors and again for push mirrors                                                                            |
| `mirror.timeout`                       | `30m`                                        | `CZ_MIRROR_TIMEOUT`                       | Time limit for one sync                                                                                                                                               |
| `secret_scanning.push_protection`      | `true`                                       | `CZ_SECRET_SCANNING_PUSH_PROTECTION`      | Refuse a push that adds a secret whose [rule](./secret-scanning.md#modes) is set to `block`. When off, scanning still runs and alerts after the push                  |
| `secret_scanning.max_blob_bytes`       | `1048576`                                    | `CZ_SECRET_SCANNING_MAX_BLOB_BYTES`       | Blobs larger than this are not scanned                                                                                                                                |
| `secret_scanning.push_timeout`         | `10s`                                        | `CZ_SECRET_SCANNING_PUSH_TIMEOUT`         | Time limit for scanning one push; past it the push is allowed and scanned after the push. Also bounds trying a custom rule                                            |
| `secret_scanning.max_blobs`            | `5000`                                       | `CZ_SECRET_SCANNING_MAX_BLOBS`            | Most blobs scanned before a push is allowed and scanned after the push. Also bounds trying a custom rule                                                              |
| `secret_scanning.backfill_timeout`     | `5m`                                         | `CZ_SECRET_SCANNING_BACKFILL_TIMEOUT`     | Time one history scan of a repository may take; past it the scan stops and the Security page says it is incomplete                                                    |
| `secret_scanning.backfill_max_blobs`   | `200000`                                     | `CZ_SECRET_SCANNING_BACKFILL_MAX_BLOBS`   | Distinct files one history scan reads before it stops as incomplete                                                                                                   |
| `ci.enabled`                           | `true`                                       | `CZ_CI_ENABLED`                           | Create workflow Runs from pushes, pull requests and dispatches. Off creates none; history stays                                                                       |
| `ci.max_jobs_per_run`                  | `50`                                         | `CZ_CI_MAX_JOBS_PER_RUN`                  | Most Jobs one Run may have after matrix expansion; a workflow over it fails the Run with a message                                                                    |
| `ci.max_steps_per_run`                 | `200`                                        | `CZ_CI_MAX_STEPS_PER_RUN`                 | Most Steps one Run may have after matrix expansion                                                                                                                    |
| `ci.max_queued_runs_per_repo`          | `20`                                         | `CZ_CI_MAX_QUEUED_RUNS_PER_REPO`          | Queued Runs a repository may hold; the oldest queued Run is cancelled when a new one arrives past it                                                                  |
| `ci.max_concurrent_runs_per_repo`      | `5`                                          | `CZ_CI_MAX_CONCURRENT_RUNS_PER_REPO`      | Runs of one repository that may be running at once; a Job of another Run waits in the queue                                                                           |
| `ci.max_job_minutes`                   | `360`                                        | `CZ_CI_MAX_JOB_MINUTES`                   | Highest `timeout-minutes` a workflow may set on a Job                                                                                                                 |
| `ci.max_log_bytes`                     | `20971520` (20 MiB)                          | `CZ_CI_MAX_LOG_BYTES`                     | Most log bytes kept per Job; the rest is dropped after one truncation line                                                                                            |
| `ci.max_artifact_bytes`                | `104857600` (100 MiB)                        | `CZ_CI_MAX_ARTIFACT_BYTES`                | Largest artifact a Job may upload, in bytes                                                                                                                           |
| `ci.max_artifacts_per_run`             | `10`                                         | `CZ_CI_MAX_ARTIFACTS_PER_RUN`             | Most artifacts one Run attempt may upload                                                                                                                             |
| `ci.log_retention`                     | `720h` (30 days)                             | `CZ_CI_LOG_RETENTION`                     | How long Job logs are kept; Run rows and statuses are kept for good                                                                                                   |
| `ci.artifact_retention`                | `720h` (30 days)                             | `CZ_CI_ARTIFACT_RETENTION`                | How long artifacts are kept                                                                                                                                           |
| `ci.max_cache_bytes`                   | `1073741824` (1 GiB)                         | `CZ_CI_MAX_CACHE_BYTES`                   | Largest dependency cache a Job may save, compressed, in bytes                                                                                                         |
| `ci.max_cache_bytes_per_repo`          | `5368709120` (5 GiB)                         | `CZ_CI_MAX_CACHE_BYTES_PER_REPO`          | Most bytes of caches one repository keeps; a save past it deletes the least recently used. `0` turns caching off                                                      |
| `ci.cache_retention`                   | `168h` (7 days)                              | `CZ_CI_CACHE_RETENTION`                   | How long a cache nobody saved or restored is kept                                                                                                                     |
| `ci.allowed_action_sources`            | none                                         | `CZ_CI_ALLOWED_ACTION_SOURCES`            | Outside repositories that `uses:` may name: `host/org/repo`, `host/org/*` or `host/*`, comma-separated in the variable. A malformed entry stops the server at startup |
| `ci.max_action_bytes`                  | `52428800` (50 MiB)                          | `CZ_CI_MAX_ACTION_BYTES`                  | Largest source of an action or a called workflow, as downloaded and as unpacked, in bytes                                                                             |
| `ci.action_retention`                  | `720h` (30 days)                             | `CZ_CI_ACTION_RETENTION`                  | How long the stored copy of an outside source that no Run uses is kept                                                                                                |
| `registry.enabled`                     | `true`                                       | `CZ_REGISTRY_ENABLED`                     | `false` makes `/v2` answer `404`                                                                                                                                      |
| `registry.max_blob_bytes`              | `5368709120` (5 GiB)                         | `CZ_REGISTRY_MAX_BLOB_BYTES`              | Largest blob one upload may be                                                                                                                                        |
| `registry.max_sessions_per_user`       | `10`                                         | `CZ_REGISTRY_MAX_SESSIONS_PER_USER`       | Open blob upload sessions per user                                                                                                                                    |
| `registry.max_inflight_bytes_per_user` | `10737418240` (10 GiB)                       | `CZ_REGISTRY_MAX_INFLIGHT_BYTES_PER_USER` | Bytes a user's open upload sessions may hold together                                                                                                                 |
| `registry.max_pending_per_user`        | `20`                                         | `CZ_REGISTRY_MAX_PENDING_PER_USER`        | Pending packages (named by a blob upload, not yet linked by a manifest push) per user                                                                                 |
| `registry.upload_ttl`                  | `24h`                                        | `CZ_REGISTRY_UPLOAD_TTL`                  | How long an upload session or a pending package lives, counted from creation                                                                                          |
| `registry.gc_grace`                    | `24h`                                        | `CZ_REGISTRY_GC_GRACE`                    | How long an unreferenced link, and then an unlinked blob, is kept before the sweep removes it                                                                         |
| `packages.max_file_bytes`              | `536870912` (512 MiB)                        | `CZ_PACKAGES_MAX_FILE_BYTES`              | Largest generic package file, in bytes                                                                                                                                |
| `release.max_asset_bytes`              | `536870912` (512 MiB)                        | `CZ_RELEASE_MAX_ASSET_BYTES`              | Largest file a release asset may be, in bytes                                                                                                                         |
| `release.max_assets`                   | `20`                                         | `CZ_RELEASE_MAX_ASSETS`                   | Most assets one release may hold                                                                                                                                      |
| `security.secret_key`                  | `""`                                         | `CZ_SECURITY_SECRET_KEY`                  | Key that encrypts stored credentials, such as mirror tokens, and the instance commit-signing key. At least 32 bytes; see [Secret key](#secret-key)                    |
| `metrics.listen_addr`                  | `""`                                         | `CZ_METRICS_LISTEN_ADDR`                  | Address of a second listener that serves only `GET /metrics`, e.g. `127.0.0.1:9090`. Empty turns it off. See [Metrics](./deployment.md#metrics)                       |
| `code_navigation.enabled`              | `true`                                       | `CZ_CODE_NAVIGATION_ENABLED`              | Go to definition, find references and symbol search; see [code-navigation](./code-navigation.md). When off, neither an administrator nor a repository can turn it on  |
| `code_navigation.max_files`            | `50000`                                      | `CZ_CODE_NAVIGATION_MAX_FILES`            | A commit with more files than this in the supported languages is searched only in the open file and its folder                                                        |
| `code_navigation.concurrent_builds`    | `2`                                          | `CZ_CODE_NAVIGATION_CONCURRENT_BUILDS`    | Commits read at once. They share two parses, so more of them costs little [memory](./code-navigation.md#memory)                                                       |
| `code_navigation.keep_days`            | `30`                                         | `CZ_CODE_NAVIGATION_KEEP_DAYS`            | Days that the names of a file are kept after the last lookup that needed them                                                                                         |
| `retention.webhook_deliveries`         | `720h` (30 days)                             | `CZ_RETENTION_WEBHOOK_DELIVERIES`         | How long webhook deliveries, payload included, are kept (`0` keeps them forever); see [Retention](#retention)                                                         |
| `retention.read_notifications`         | `2160h` (90 days)                            | `CZ_RETENTION_READ_NOTIFICATIONS`         | How long read notifications are kept, counted from when they were created (`0` keeps them forever)                                                                    |
| `accounts.username_hold`               | `2160h` (90 days)                            | `CZ_ACCOUNTS_USERNAME_HOLD`               | How long nobody else can take a username after its account was renamed (`0` = not held); see [username-rename](./username-rename.md#the-hold)                         |
| `advisories.stale_after`               | `720h` (30 days)                             | `CZ_ADVISORIES_STALE_AFTER`               | Age after which the Dependencies page says the advisory feed is out of date                                                                                           |
| `advisories.external_links`            | `true`                                       | `CZ_ADVISORIES_EXTERNAL_LINKS`            | Registry and osv.dev links on the Dependencies page; `false` removes every outbound link, for an air-gapped install                                                   |
| `advisories.registry_urls.<mgr>`       | the public registry                          | `CZ_ADVISORIES_REGISTRY_URLS_<MGR>`       | Base URL of a manager's package links; see [Registry links](./dependency-advisories.md#registry-links)                                                                |

### Secret key

`security.secret_key` encrypts secrets the server has to read back later. Each use gets its own key, derived with
HKDF-SHA256, and values are sealed with AES-256-GCM. When it is unset, features that store such secrets refuse to store
them and say which setting to set.

The instance signing key is one of those secrets: the server signs the commits it makes (merges, squashes, web edits)
with an Ed25519 key it generates on first use and seals under `security.secret_key`. With no secret key those commits
stay unsigned, and the server logs a warning at startup. A superadmin sees the key's public half and rotates it under
**Commit signing** on `/admin/settings`; retired keys stay trusted, so older commits stay Verified. After the secret key
changes, rotate once to get a readable key.

Generate one with `openssl rand -base64 32`. The string is used as-is, at least 32 bytes. Keep it apart from
`auth.jwt_secret`, so rotating the JWT secret never touches stored credentials. **Losing or changing the key makes every
stored credential unreadable;** they then have to be entered again.

### Environment Variable Mapping

All config keys can be overridden via environment variables using the `CZ_` prefix. Dots become underscores:
`auth.jwt_secret` becomes `CZ_AUTH_JWT_SECRET`. Viper handles the mapping automatically.

### Rate limits

Each request counts against one resource's budget for its subject, per `rate_limit.window`:

- **Resources.** `git` is `…/info/refs`, `…/git-upload-pack` and `…/git-receive-pack`: a clone, fetch or push is two
  requests. `archive` is `GET /{owner}/{repo}/archive/…` and a commit's `.patch` or `.diff` download. `search` is
  `/search`, `/search/code`, `/search/suggest`, `/search/people`, `/search/palette` and `/search/palette/files`. `core`
  is everything else. Static assets (`/static/*`, `/htmx.min.js`, `/alpine.min.js`, `/favicon.ico`) and avatars
  (`/avatars/*`) aren't counted.
- **Subjects.** A signed-in user has two buckets, each with the full `authenticated` budget: `web` for browser sessions,
  and `token` shared by all of their personal access tokens and OAuth-app tokens. Anything else, including a credential
  that doesn't verify and a token bound to a signing key (whose signature only the route can check), counts against the
  client's IPv4 address or IPv6 /64 with the `anonymous` budget.
- `0` makes a budget unlimited. A negative budget, or a window that isn't positive, stops the server at startup.

The per-IP limits on sign-up and password login (see [Deployment](./deployment.md#behind-a-reverse-proxy)) apply on top
and can't be configured. Behind a proxy, set `server.trusted_proxies`, or every anonymous client shares the proxy's
budget. Git over SSH isn't rate-limited. API clients see their budget in response headers; see
[Rate limits](./api-reference.md#rate-limits).

```yaml
rate_limit:
  window: 1h
  git:
    anonymous: 500
  archive:
    anonymous: 0 # unlimited
```

### Quotas

Four limits, all off (`0`) by default (plus the package and LFS limits below), so upgrading changes nothing until you
set one. Every user gets the same quota and so does every organization; there are no per-owner overrides. A superadmin's
personal account is exempt, but organizations are always subject to theirs. A negative value stops the server at
startup.

- **Repositories.** An owner's live repositories, those not in the trash, so deleting one frees its slot at once. At the
  limit, an owner can't create, fork, import, generate from a template, restore, or be handed a repository by a transfer
  (checked when the transfer is offered and again when it is accepted). The refusal is `403` with
  `{"error":"repository quota reached (50 of 50)"}`.
- **Storage.** The on-disk size of each live repository's git directory plus its wiki, summed. Gists don't count. A push
  is capped at the space left, and is refused like an oversized pack (`413` over HTTP, a message on stderr over SSH)
  naming the usage and the quota. A push that only deletes refs still goes through, so an owner at the limit can free
  space. Web file commits and wiki edits are refused at or over the quota; deleting a file or a wiki page is not.
- **How size is kept.** `repositories.size_bytes` is measured at startup for any repository without one, and again in
  the background after a push, a web commit, a wiki change, an import, a mirror sync, a fork, a template creation, a
  restore, and `cz-admin gc`. Usage can lag a write by one measurement. Unpacked loose objects count at full size until
  `cz-admin gc` prunes them.
- **Packages.** (See [package-registry](./package-registry.md#quotas-and-limits).) `quota.{user,org}.package_bytes` is
  counted apart from storage, against the owner whose name the package carries (the path owner): each distinct blob
  linked from its packages once, including pending ones, plus generic files and the bytes of open upload sessions. A
  blob two packages share counts once for that owner, and again for another owner that links it. A superadmin's personal
  account is exempt. Going over refuses the push or upload naming usage and quota. Zero or a negative `registry.*` or
  `packages.*` limit, or a non-positive TTL or grace, stops the server at startup.
- **LFS.** (See [git-lfs](./git-lfs.md#quota).) `quota.{user,org}.lfs_bytes` is counted apart from storage and packages:
  each distinct object the owner's live repositories link, once.
- **Not exact.** A check and the create that follows aren't atomic, so creates racing each other can overshoot the
  repository limit by a few. A pack is capped at the space left when the push starts, so two simultaneous pushes can
  both fit and together pass the quota.

User Settings and an organization's settings show one line, such as `Repositories 12 of 50 · Storage 1.2 GiB of 10 GiB`,
naming only the limits that are set.

```yaml
quota:
  user:
    repos: 50
    storage_bytes: 10737418240 # 10 GiB
  org:
    repos: 200
```

### Retention

A daily sweep, first run ten minutes after the server starts, deletes rows that otherwise grow forever and make every
backup larger:

- **Webhook deliveries** older than `retention.webhook_deliveries`, payload and response included, unless the delivery
  is still due a retry. The delivery log on a hook's settings page shows the newest 50 anyway.
- **Read notifications** created more than `retention.read_notifications` ago, except those on a thread the user saved.
  Unread ones are never swept, whatever their age.

`0` keeps that table's rows forever, and a negative value stops the server at startup. Deletes run in batches of 5,000
so they don't hold long locks.

These are kept on purpose and have no retention setting: `audit_log`, the record of who did what, and `events`, the
activity feeds. CI logs, artifacts, caches and outside actions have their own `ci.log_retention`,
`ci.artifact_retention`, `ci.cache_retention` and `ci.action_retention`.

```yaml
retention:
  webhook_deliveries: 168h # 7 days
  read_notifications: 0 # keep
```

---

## Config File (`config.yaml`)

Cloudzilla looks for `config.yaml` in the current directory by default. Override with `--config <path>`.

### Minimal Development Config

```yaml
database:
  dsn: postgres://cloudzilla:cloudzilla@localhost:5432/cloudzilla?sslmode=disable

auth:
  allow_insecure_jwt_secret: true # the default dev secret; never on a reachable server
```

### Production Config

```yaml
server:
  port: 8080
  host: "0.0.0.0"
  base_url: "https://git.example.com"

database:
  dsn: postgres://cloudzilla:strongpassword@localhost/cloudzilla?sslmode=disable
  max_open_conns: 25
  max_idle_conns: 10

auth:
  jwt_secret: "<openssl rand -hex 32>"
  jwt_expiry: 24h
  cookie_name: cz_token

git:
  repos_root: /var/lib/cloudzilla/git-repos
  ssh_port: 2222
  ssh_host_key: /etc/cloudzilla/ssh_host_key

storage:
  backend: local
  local:
    root: /var/lib/cloudzilla/storage

security:
  secret_key: "replace-with-at-least-32-random-bytes"

metrics:
  listen_addr: "127.0.0.1:9090"

smtp:
  host: "smtp.example.com"
  port: 587
  username: "user@example.com"
  password: "your-smtp-password"
  from: "noreply@example.com"
  tls: true
```

---

## Docker Configuration

Override any setting via environment variables in `docker-compose.yml`:

```yaml
environment:
  CZ_AUTH_JWT_SECRET: "<openssl rand -hex 32>"
  CZ_SERVER_BASE_URL: "https://git.example.com" # https: cookies get Secure and responses send HSTS
```

### Email (SMTP)

Email notifications and email verification are disabled when `CZ_SMTP_HOST` is empty (the default). To enable:

```yaml
environment:
  CZ_SMTP_HOST: "smtp.example.com"
  CZ_SMTP_PORT: "587"
  CZ_SMTP_USERNAME: "user@example.com"
  CZ_SMTP_PASSWORD: "your-smtp-password"
  CZ_SMTP_FROM: "noreply@example.com"
  CZ_SMTP_TLS: "true"
```

Verification and password reset links point at `server.base_url`, so set it to the public URL. Without SMTP, nobody can
reset a forgotten password from `/login`; the reset page names the active superadmins, and a superadmin issues a link
from `/admin/users/{username}` or prints one with [`cz-admin password-reset-link`](#cz-admin-password-reset-link).
Without SMTP, addresses stay unverified, which keeps Google sign-in from linking to existing accounts by email; a
superadmin can mark an address verified from `/admin/settings`. See
[Email Verification](./access-control.md#email-verification).

### Passkeys and the base URL

A [passkey](./access-control.md#passkeys) works only at the hostname it was made for, which is the one in
`server.base_url`. Passkeys are on when that URL is https with a full hostname such as `git.example.com`, or is on
`localhost`. With an IP address, a name without a dot or plain http, browsers refuse them, so Cloudzilla turns them off
and logs a warning at startup. There is no setting of its own.

Changing the hostname stops every existing passkey from working, but locks nobody out: passwords, Google, LDAP, SAML and
2FA codes don't depend on it. `/admin/settings` says how many passkeys are affected. Their owners add new ones; going
back to the old hostname brings the old ones back. Changing only the port or the path keeps them.

### Persistent Data (Docker volumes)

| What             | Volume            | Container Path                                             |
| ---------------- | ----------------- | ---------------------------------------------------------- |
| PostgreSQL data  | `postgres_data`   | (managed by PostgreSQL container)                          |
| Git repositories | `cloudzilla_data` | `/data/git-repos/`                                         |
| Uploaded files   | `cloudzilla_data` | `/data/storage/` (avatars; see [storage](./storage.md))    |
| SSH host key     | `cloudzilla_data` | `/data/cloudzilla_host_key` (auto-generated on first boot) |

---

## Production Deployment (Binary / systemd)

### 1. Build the binary

```bash
make build
```

Produces `dist/cloudzilla` (HTTP server), `dist/cz-admin` (the operator tool, which reads this config and the database),
`dist/cz` (the separate remote client for developers; see [cli](./cli.md)) and `dist/cz-runner` (the CI runner; see
[ci](./ci.md#runners)). No Node.js required -- the binary embeds all templates and compiled CSS.

### 2. Copy to server

```bash
scp dist/cloudzilla dist/cz-admin user@yourserver:/usr/local/bin/
```

### 3. Create directories and config

```bash
sudo mkdir -p /etc/cloudzilla
sudo mkdir -p /var/lib/cloudzilla/git-repos /var/lib/cloudzilla/storage
```

Write `/etc/cloudzilla/config.yaml` (see Production Config above).

### 4. Generate the SSH host key

```bash
ssh-keygen -t ed25519 -f /etc/cloudzilla/ssh_host_key -N ""
```

This key is stable -- clients store its fingerprint in `~/.ssh/known_hosts`. Replacing it later causes
`WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED` errors.

### 5. Run migrations

```bash
cz-admin migrate --config /etc/cloudzilla/config.yaml
```

### 6. Create the superadmin account

Open `http://yourdomain.com` -- you will be redirected to `/setup` to create the superadmin account via the web wizard.

### 7. Run as a systemd service

`/etc/systemd/system/cloudzilla.service`:

```ini
[Unit]
Description=Cloudzilla Git Forge
After=network.target

[Service]
ExecStart=/usr/local/bin/cloudzilla --config /etc/cloudzilla/config.yaml
Restart=on-failure
User=cloudzilla
WorkingDirectory=/var/lib/cloudzilla

[Install]
WantedBy=multi-user.target
```

```bash
sudo useradd --system --no-create-home cloudzilla
sudo chown -R cloudzilla:cloudzilla /var/lib/cloudzilla /etc/cloudzilla
sudo systemctl daemon-reload
sudo systemctl enable --now cloudzilla
```

### 8. Reverse proxy (recommended)

Run Nginx or Caddy in front of Cloudzilla on port 443. Example Caddy config:

```
yourdomain.com {
    reverse_proxy localhost:8080
}
```

SSH git traffic (port 2222) bypasses the reverse proxy -- open that port directly in your firewall if needed.

---

## CLI Reference

All commands accept `--config <path>` to override the default config file location.

### `cz-admin migrate`

Run pending database migrations.

```bash
cz-admin migrate
cz-admin migrate --config /etc/cloudzilla/config.yaml
```

Migrations are embedded in the binary and run in order. Safe to run repeatedly -- already-applied migrations are
skipped. A run holds a Postgres advisory lock, so concurrent runs (another `cz-admin migrate`, or servers with
`database.auto_migrate`) wait for it, and each migration commits together with its `schema_migrations` row.

### `cz-admin seed`

Fill a fresh instance with test data for manual testing: a superadmin (`siteadmin`, `admin@example.test`), 100 users, 10
organizations and 150 repositories with a year of backdated git history, plus issues, milestones, pull requests,
reviews, project boards with cards of every kind (one board closed), discussions, releases, stars and gists.

Besides that random activity, every repository gets one connected set of work with every field filled in: a website and
license, dated, overdue and closed milestones, issues with a priority, assignees, labels and comments (one pinned, one
locked, one private with an assignee), a reviewed pull request with open and resolved threads, a draft and a closed one
with commit statuses, one that conflicts with its base, two [Stacks](./stacked-prs.md) (one of three that is ready to
merge up to its out-of-date draft, one of two whose upper pull request needs a restack), a pushed branch without a pull
request, a board, a discussion in each category (one answered, one locked), an ordered wiki, and a release with files
plus a prerelease and a draft. The random issues keep some empty fields, so filters such as `no:milestone` still find
something. Every account gets three saved replies. The superadmin always owns two private repositories, or fewer when
the seed makes under eight.

Every repository holds a small program in its main language, and in a second one if it has two: Go, Python, TypeScript,
JavaScript, Rust or Ruby. It has an entry point, a service, a store, printers and a test, and the files that the history
adds call functions in it and in each other, so [code navigation](./code-navigation.md) has places to go to in every
file. The programs are in `internal/seed/programs/`.

The superadmin's first repository is a busy one, with over 20 branches, over 10 tags and up to 12 contributors, so its
lists page or cut. The first public repository with two contributors has a [private branch](./private-branches.md) with
a pull request and one person invited. The superadmin also gets a fork with a pull request open upstream, on top of
`--repos`, and gists that share a description, have none, or are private. One gist by somebody else has stars, comments
and a fork. Two repositories are offered to the superadmin, who also joins two teams in each of their organizations.

Last, the command spreads the times of activity, review requests, assignments, mentions, open issues, open pull requests
and repository updates over the two weeks before the run, so lists grouped by time have something in every group.

Two accounts review a pull request and reply to a discussion in that first repository and are then deleted, so the pages
that name people also show the ghost. The audit log gets sign-ins, repository creations, renames and administrator
actions, with IPv4 and IPv6 addresses and one entry from the command line. They all carry the time of the seed.

Every repository the superadmin owns, apart from the fork, carries `.cloudzilla/workflows/ci.yml`, and the one with the
most unmerged pull requests gets finished workflow runs (passed, failed and cancelled on `main`, one on each unmerged
pull request branch, with logs and `ci/` commit statuses), played by a repository runner named `seed-runner`; with
`ci.enabled` off there are none. Logs go to the configured `storage` backend. The default size takes about a minute.

In development, seed the dev instance right after migrating it:

```bash
make migrate
make seed
make dev
```

`make seed` reads `config.yaml` like `make dev` does, so it fills the dev database and writes the bare repositories to
`./git-repos`, where the server reads them. It refuses to run unless the database has no accounts and `git.repos_root`
is empty. To reseed, stop `make dev`, then recreate the database and empty `./git-repos`:

```bash
docker compose exec postgres dropdb -U cloudzilla --force cloudzilla
docker compose exec postgres createdb -U cloudzilla cloudzilla
rm -rf git-repos
make migrate && make seed
```

To keep your dev data, seed a scratch database and repos root instead, and start the server from the same shell so it
reads both. A server pointed at another `git.repos_root` lists the seeded repositories with no files, branches or tags.

```bash
docker compose exec postgres createdb -U cloudzilla cloudzilla_seed
export CZ_DATABASE_DSN=postgres://cloudzilla:cloudzilla@localhost:5432/cloudzilla_seed?sslmode=disable
export CZ_GIT_REPOS_ROOT=./git-repos-seed
make migrate && make seed
make dev
```

`make seed` uses the default size; for another, run `cz-admin seed` (or `go run ./cmd/cz-admin/. seed`) with the flags
below. Run the server with the seed's `server.base_url`: commit authors use noreply addresses built from it.

| Flag         | Default           | Meaning                                         |
| ------------ | ----------------- | ----------------------------------------------- |
| `--users`    | `100`             | Users besides the superadmin                    |
| `--orgs`     | `10`              | Organizations                                   |
| `--repos`    | `150`             | Repositories                                    |
| `--seed`     | `1`               | Random seed; the same seed builds the same data |
| `--password` | `cloudzilla-seed` | Password for every seeded account               |

SMTP is switched off for the run, so the notifications it creates send no email.

### `cz-admin password-reset-link`

Print a single-use link that lets a user choose a new password, for when the instance can't send email or the user can't
receive it. It works for 24 hours and replaces any link the user already has.

```bash
cz-admin password-reset-link alice --config /etc/cloudzilla/config.yaml
```

The link is built from `server.base_url`. Accounts created through Google, LDAP or SAML sign-up have no password, so the
command refuses them. It also refuses a suspended account: unsuspend it first. Unlike an emailed link, this one doesn't
mark the user's email address verified. Each link is recorded as `user.password.reset_link` in the audit log. A 2FA
account still needs its TOTP or backup code to use the link; if those are lost too, run
[`reset-2fa`](#cz-admin-reset-2fa) first. See
[Resetting a forgotten password](./access-control.md#resetting-a-forgotten-password).

### `cz-admin reset-2fa`

Turn off two-factor authentication for a user who has lost their authenticator and backup codes, such as a sole
superadmin with no other admin to reset it from `/admin/users`.

```bash
cz-admin reset-2fa alice --config /etc/cloudzilla/config.yaml
```

It clears the TOTP secret, flag and backup codes through the same code as the admin `reset-2fa` action, records
`admin.user.2fa_reset` in the audit log with no actor ID and the actor name `cz-admin` (rows written before the rename
show `cloudzilla-cli`), and mails the user the same security notice when SMTP is configured. A failed notice prints a
warning but doesn't undo the reset. It doesn't sign the user out or touch their password, and doesn't revoke a password
reset link already issued. For a user without 2FA, it says so and changes nothing. A suspended account is reset but
stays suspended. Passkeys stay too, and the command says so when there are any. See
[Two-factor authentication](./access-control.md#two-factor-authentication).

### `cz-admin remove-passkeys`

Remove all of a user's passkeys, such as after a lost or stolen device.

```bash
cz-admin remove-passkeys alice --config /etc/cloudzilla/config.yaml
```

It does what the admin `remove-passkeys` action does, records `admin.user.passkeys_remove` with the count, no actor ID
and the actor name `cz-admin`, and mails the user a security notice when SMTP is configured. A failed notice prints a
warning. 2FA, the password and sessions stay as they are. For a user without passkeys, it says so and changes nothing.
See [Passkeys](./access-control.md#passkeys).

### `cz-admin ip-allowlist`

List and change the [IP allowlist](./access-control.md#ip-allowlist) from the server, as `/admin/access-policies` does.
It is the way back in for an operator the allowlist shuts out.

```bash
cz-admin ip-allowlist list
cz-admin ip-allowlist add 203.0.113.0/24 "Office VPN"
cz-admin ip-allowlist add 2001:db8::1
cz-admin ip-allowlist disable 3
cz-admin ip-allowlist disable --all
```

`add` takes a CIDR range or a single address and an optional label, and refuses `/0`. `disable --all` disables every
rule, which lets every address in. Unlike the page, the command doesn't refuse a change that would block some address.
Each change is recorded in the audit log (`admin.ip_allowlist.add` or `.disable`) with no actor ID and the actor name
`cz-admin`. A running server follows within 10 seconds.

### `cz-admin gc`

Prune loose objects that no ref reaches and that are older than the grace period. That includes the commits only a
[deleted pull request](./deleting.md#pull-requests) held. Objects in a pack, such as those of an import, are never
pruned.

```bash
cz-admin gc --dry-run
cz-admin gc --repo alice/project --grace 336h
```

| Flag        | Default | Meaning                                         |
| ----------- | ------- | ----------------------------------------------- |
| `--grace`   | `336h`  | Minimum age before an unreferenced object goes  |
| `--dry-run` | off     | Report what would be pruned without deleting it |
| `--repo`    | all     | Prune one repository (`owner/name`)             |

### `cz-admin lfs prune`

Unlink LFS objects that no ref's history points to.

```bash
cz-admin lfs prune --dry-run
cz-admin lfs prune --repo owner/name
```

Per repository, it unlinks the objects linked longer ago than `lfs.gc_grace` that no pointer in the history of any ref
names; the hourly sweep then deletes what nothing links. `--dry-run` reports without changing. It walks every ref's full
history, so run it off-peak. See [git-lfs](./git-lfs.md#push-integrity).

### `cz-admin advisories`

Load the offline OSV advisory feed the Dependencies page flags vulnerable versions from, and show what is loaded.

```bash
cz-admin advisories sync --from ./osv/            # a directory of OSV JSON (and .zip files)
cz-admin advisories sync --from npm-all.zip       # an OSV dump, such as <Ecosystem>/all.zip
cz-admin advisories sync --from https://osv-vulnerabilities.storage.googleapis.com/npm/all.zip
cz-admin advisories status
```

`sync` replaces, per ecosystem found in the input, that ecosystem's advisories in one transaction and prints what it
loaded and skipped. A URL is fetched by the command, never by the server. `status` lists each ecosystem's advisory
count, sync time and source. See [dependency-advisories](./dependency-advisories.md#advisory-feed).

### `cz-admin stats backfill`

Recompute contributor and heatmap stats from git history for one repository (`--repo`) or all of them (`--all`). It is a
dry run unless `--apply` is given. Commits that are only on [private branches](./private-branches.md) are not counted.

```bash
cz-admin stats backfill --all
cz-admin stats backfill --repo alice/project --apply
```

### `cz-admin migrate-storage`

Copy the local storage root to the S3 bucket configured in `storage.s3.*`. Steps and flags are in
[Moving from local disk to S3](./storage.md#moving-from-local-disk-to-s3).

### `cz-admin backup`

Write the database, repositories, local storage root and SSH host key to one tar archive (mode 0600). The rows of
`symbol_files` are left out, because the server reads them from Git again.

```bash
cz-admin backup --output /backups/cloudzilla.tar
cz-admin backup --output - | zstd > cloudzilla.tar.zst
```

| Flag        | Default    | Meaning                                                                                                                |
| ----------- | ---------- | ---------------------------------------------------------------------------------------------------------------------- |
| `--output`  | (required) | Archive path, or `-` for stdout. The archive is built beside the path and renamed, so a failure leaves no partial file |
| `--pg-dump` | `pg_dump`  | `pg_dump` binary. Its major version must be at least the server's                                                      |

It fails before writing anything when `pg_dump` is missing or older than the server. The archive holds secrets: store it
encrypted. See [Backup and restore](./deployment.md#backup-and-restore).

### `cz-admin restore`

Rebuild an empty instance from a backup archive.

```bash
cz-admin restore --input /backups/cloudzilla.tar
zstd -dc cloudzilla.tar.zst | cz-admin restore --input -
```

| Flag                 | Default      | Meaning                                             |
| -------------------- | ------------ | --------------------------------------------------- |
| `--input`            | (required)   | Archive path, or `-` for stdin                      |
| `--pg-restore`       | `pg_restore` | `pg_restore` binary                                 |
| `--replace-host-key` | off          | Overwrite a different SSH host key already in place |

It refuses a database that already has tables, a non-empty `git.repos_root`, an unknown format version, an unsafe tar
entry and a backup with a migration the binary lacks. Then it restores the database, extracts the repositories, writes
the host key (mode 0600), applies newer migrations and prints repository rows without a directory and directories
without a row. Sign-ins survive only with the same `auth.jwt_secret`. See
[Backup and restore](./deployment.md#backup-and-restore).

### `cz-runner`

The CI runner is a separate binary (`make build-runner`) with its own config file, not the server's `config.yaml`:
`cz-runner register` writes it and `cz-runner run` reads it. Keys, flags and hardening are in [ci](./ci.md#runners).

### Instance management

User and repository management is handled through the web UI:

- `/setup` -- first-run superadmin creation
- `/admin/runners` -- CI runners and the read-only `ci.*` limits ([ci](./ci.md#runners))
- `/admin/settings` -- site settings, invitation management, the Markdown terms of service and the account recovery
  contact: an email address or http(s) URL, stored in `site_settings` under `recovery_contact`, that the password
  recovery page offers, with a button, in place of administrator usernames when the instance can't send email. `/setup`
  asks for it when `smtp.host` is empty, and both pages warn while it is unset
- `/terms` -- the terms of service, public; the text lives in `site_settings` under `terms_content` and falls back to a
  default for a self-hosted instance until a superadmin saves their own (50,000 characters at most; saving an empty text
  restores the default)
- Invite system for subsequent users (when registration is disabled)
