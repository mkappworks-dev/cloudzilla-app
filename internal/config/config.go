package config

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/viper"

	"github.com/mkappworks-dev/cloudzilla-app/internal/secretbox"
)

// DevJWTSecret is the default jwt_secret; the server refuses it unless auth.allow_insecure_jwt_secret is set.
const DevJWTSecret = "dev-only-do-not-use-in-production-override-via-CZ_AUTH_JWT_SECRET"

// MinJWTSecretLen is the shortest auth.jwt_secret the server accepts: 32 bytes, the HS256 key size.
const MinJWTSecretLen = 32

// Secrets this repo's config files and docs have shipped: an install that copied one signs sessions with a public key.
var knownJWTSecrets = []string{
	DevJWTSecret,
	"change-me-in-production",
	"dev-secret-change-in-production",
	"replace-with-a-long-random-string",
}

// Config holds the full application configuration loaded from YAML and environment variables.
type Config struct {
	Server         ServerConfig         `mapstructure:"server"`
	Database       DatabaseConfig       `mapstructure:"database"`
	Auth           AuthConfig           `mapstructure:"auth"`
	Git            GitConfig            `mapstructure:"git"`
	OAuth          OAuthConfig          `mapstructure:"oauth"`
	SMTP           SMTPConfig           `mapstructure:"smtp"`
	Import         ImportConfig         `mapstructure:"import"`
	RateLimit      RateLimitConfig      `mapstructure:"rate_limit"`
	Quota          QuotaConfig          `mapstructure:"quota"`
	Webhook        WebhookConfig        `mapstructure:"webhook"`
	Storage        StorageConfig        `mapstructure:"storage"`
	Security       SecurityConfig       `mapstructure:"security"`
	Mirror         MirrorConfig         `mapstructure:"mirror"`
	SecretScanning SecretScanningConfig `mapstructure:"secret_scanning"`
	Release        ReleaseConfig        `mapstructure:"release"`
	CI             CIConfig             `mapstructure:"ci"`
	Registry       RegistryConfig       `mapstructure:"registry"`
	LFS            LFSConfig            `mapstructure:"lfs"`
	Packages       PackagesConfig       `mapstructure:"packages"`
	Metrics        MetricsConfig        `mapstructure:"metrics"`
	Retention      RetentionConfig      `mapstructure:"retention"`
	Advisories     AdvisoriesConfig     `mapstructure:"advisories"`
}

// DefaultRegistryURLs is the public registry each package manager's package names link to.
var DefaultRegistryURLs = map[string]string{
	"go":       "https://pkg.go.dev",
	"npm":      "https://www.npmjs.com/package",
	"pip":      "https://pypi.org/project",
	"cargo":    "https://crates.io/crates",
	"rubygems": "https://rubygems.org/gems",
}

// AdvisoriesConfig holds the dependency page's registry links and advisory feed settings.
type AdvisoriesConfig struct {
	// StaleAfter is the feed age past which the Dependencies page says the advisory data is out of date.
	StaleAfter time.Duration `mapstructure:"stale_after"`
	// ExternalLinks false removes every outbound registry and advisory link, for an air-gapped install.
	ExternalLinks bool `mapstructure:"external_links"`
	// RegistryURLs maps a package manager to the base URL its package names link to.
	RegistryURLs map[string]string `mapstructure:"registry_urls"`
}

func (c AdvisoriesConfig) validate() error {
	if c.StaleAfter <= 0 {
		return fmt.Errorf("advisories.stale_after must be positive, got %s", c.StaleAfter)
	}
	for mgr, base := range c.RegistryURLs {
		key := "advisories.registry_urls." + mgr
		if _, ok := DefaultRegistryURLs[mgr]; !ok {
			return fmt.Errorf("%s: unknown package manager %q", key, mgr)
		}
		u, err := url.Parse(base)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("%s must be an absolute http or https URL, got %q", key, base)
		}
	}
	return nil
}

// RetentionConfig is how long the daily sweep keeps rows that only grow. Zero keeps them forever.
type RetentionConfig struct {
	WebhookDeliveries time.Duration `mapstructure:"webhook_deliveries"`
	ReadNotifications time.Duration `mapstructure:"read_notifications"`
}

func (c RetentionConfig) validate() error {
	if c.WebhookDeliveries < 0 || c.ReadNotifications < 0 {
		return fmt.Errorf("retention: durations can't be negative (0 keeps rows forever)")
	}
	return nil
}

// ServerConfig holds HTTP server settings.
type ServerConfig struct {
	Port         int           `mapstructure:"port"`
	Host         string        `mapstructure:"host"`
	BaseURL      string        `mapstructure:"base_url"`
	ReadTimeout  time.Duration `mapstructure:"read_timeout"`
	WriteTimeout time.Duration `mapstructure:"write_timeout"`
	// TrustedProxies lists the IPs or CIDRs of reverse proxies whose
	// X-Forwarded-For header is believed. Empty means clients connect directly.
	TrustedProxies []string `mapstructure:"trusted_proxies"`
}

// DatabaseConfig holds PostgreSQL connection settings.
type DatabaseConfig struct {
	DSN          string `mapstructure:"dsn"`
	MaxOpenConns int    `mapstructure:"max_open_conns"`
	MaxIdleConns int    `mapstructure:"max_idle_conns"`
	// AutoMigrate applies pending migrations at server start. Off by default so an
	// upgrade changes the schema only when an operator chooses to.
	AutoMigrate bool `mapstructure:"auto_migrate"`
}

// AuthConfig holds JWT and cookie authentication settings.
type AuthConfig struct {
	JWTSecret  string        `mapstructure:"jwt_secret"`
	JWTExpiry  time.Duration `mapstructure:"jwt_expiry"`
	CookieName string        `mapstructure:"cookie_name"`
	// CookieSecureSetting is auto, true or false as configured; Load resolves it into CookieSecure.
	CookieSecureSetting string `mapstructure:"cookie_secure"`
	CookieSecure        bool   `mapstructure:"-"`
	// AllowInsecureJWTSecret lets the server start on a known or short jwt_secret. For local development only.
	AllowInsecureJWTSecret bool `mapstructure:"allow_insecure_jwt_secret"`
	// AdminModeTTL is how long a superadmin's admin mode lasts once entered.
	AdminModeTTL time.Duration `mapstructure:"admin_mode_ttl"`
}

// CheckJWTSecret refuses a jwt_secret anyone could know or guess, since it signs every session.
func (a AuthConfig) CheckJWTSecret() error {
	if a.AllowInsecureJWTSecret {
		return nil
	}
	for _, known := range knownJWTSecrets {
		if a.JWTSecret == known {
			return errors.New("auth.jwt_secret is a value published in Cloudzilla's repository; set CZ_AUTH_JWT_SECRET to a random secret (openssl rand -hex 32)")
		}
	}
	if n := len(a.JWTSecret); n < MinJWTSecretLen {
		return fmt.Errorf("auth.jwt_secret must be at least %d bytes, got %d; generate one with openssl rand -hex 32", MinJWTSecretLen, n)
	}
	return nil
}

// GitConfig holds git repository storage and SSH server settings.
type GitConfig struct {
	ReposRoot  string `mapstructure:"repos_root"`
	SSHPort    int    `mapstructure:"ssh_port"`
	SSHHostKey string `mapstructure:"ssh_host_key"`
	// MaxPackBytes caps the post-decompression size of a pushed pack on
	// both transports. Zero disables the cap.
	MaxPackBytes int64 `mapstructure:"max_pack_bytes"`
	// SSHMaxSession is the absolute lifetime of an SSH connection — a
	// backstop against slow-trickle connections that defeat the idle
	// timeout. Zero disables it.
	SSHMaxSession time.Duration `mapstructure:"ssh_max_session"`
}

// ImportConfig holds repository import settings.
type ImportConfig struct {
	// Off by default, so a user can't make the server probe its own network.
	AllowLocalNetworks bool          `mapstructure:"allow_local_networks"`
	Timeout            time.Duration `mapstructure:"timeout"`
}

// WebhookConfig holds webhook delivery settings.
type WebhookConfig struct {
	// Off by default, so a repo manager can't make the server post into its own network.
	AllowLocalNetworks bool `mapstructure:"allow_local_networks"`
}

// RateLimitConfig holds the per-subject request budgets of each resource, per Window.
type RateLimitConfig struct {
	Enabled bool          `mapstructure:"enabled"`
	Window  time.Duration `mapstructure:"window"`
	Core    RateBudget    `mapstructure:"core"`
	Git     RateBudget    `mapstructure:"git"`
	Archive RateBudget    `mapstructure:"archive"`
	Search  RateBudget    `mapstructure:"search"`
	// Registry is the /v2 container registry; a pull of a large image makes many requests.
	Registry RateBudget `mapstructure:"registry"`
	LFS      RateBudget `mapstructure:"lfs"`
}

// RateBudget is a resource's budget for signed-in and anonymous subjects. Zero is unlimited.
type RateBudget struct {
	Authenticated int `mapstructure:"authenticated"`
	Anonymous     int `mapstructure:"anonymous"`
}

func (c RateLimitConfig) validate() error {
	if !c.Enabled {
		return nil
	}
	if c.Window <= 0 {
		return fmt.Errorf("rate_limit.window must be positive, got %s", c.Window)
	}
	budgets := []struct {
		name string
		b    RateBudget
	}{{"core", c.Core}, {"git", c.Git}, {"archive", c.Archive}, {"search", c.Search}, {"registry", c.Registry}, {"lfs", c.LFS}}
	for _, r := range budgets {
		if r.b.Authenticated < 0 || r.b.Anonymous < 0 {
			return fmt.Errorf("rate_limit.%s: budgets can't be negative (0 is unlimited)", r.name)
		}
	}
	return nil
}

// QuotaConfig holds the limits every user and every org gets. Zero is unlimited.
type QuotaConfig struct {
	User QuotaLimits `mapstructure:"user"`
	Org  QuotaLimits `mapstructure:"org"`
}

// QuotaLimits caps an owner's live repositories, the disk their git and wiki dirs use, and their package bytes.
type QuotaLimits struct {
	Repos        int   `mapstructure:"repos"`
	StorageBytes int64 `mapstructure:"storage_bytes"`
	// PackageBytes is separate from StorageBytes: package blobs live on the storage Backend, not in git dirs.
	PackageBytes int64 `mapstructure:"package_bytes"`
	// LFSBytes counts each LFS object an owner's repositories link, once.
	LFSBytes int64 `mapstructure:"lfs_bytes"`
}

func (c QuotaConfig) validate() error {
	for _, o := range []struct {
		name string
		l    QuotaLimits
	}{{"user", c.User}, {"org", c.Org}} {
		if o.l.Repos < 0 || o.l.StorageBytes < 0 || o.l.PackageBytes < 0 || o.l.LFSBytes < 0 {
			return fmt.Errorf("quota.%s: limits can't be negative (0 is unlimited)", o.name)
		}
	}
	return nil
}

// StorageConfig selects where uploaded objects, such as avatars, are kept.
type StorageConfig struct {
	Backend string             `mapstructure:"backend"`
	Local   LocalStorageConfig `mapstructure:"local"`
	S3      S3StorageConfig    `mapstructure:"s3"`
}

type LocalStorageConfig struct {
	Root string `mapstructure:"root"`
}

// S3StorageConfig works for AWS and S3-compatible servers. Without both keys
// the AWS SDK's default credential chain applies.
type S3StorageConfig struct {
	Endpoint        string `mapstructure:"endpoint"`
	Region          string `mapstructure:"region"`
	Bucket          string `mapstructure:"bucket"`
	AccessKeyID     string `mapstructure:"access_key_id"`
	SecretAccessKey string `mapstructure:"secret_access_key"`
	PathStyle       bool   `mapstructure:"path_style"`
	Prefix          string `mapstructure:"prefix"`
}

// MetricsConfig holds the Prometheus listener settings.
type MetricsConfig struct {
	// Empty turns the listener off. The address must stay private: /metrics has no auth.
	ListenAddr string `mapstructure:"listen_addr"`
}

// MaxMirrorInterval is the longest sync interval a pull mirror may have.
const MaxMirrorInterval = 30 * 24 * time.Hour

// MirrorConfig holds pull-mirror settings.
type MirrorConfig struct {
	// Disabling stops syncs and hides mirror options; existing mirrors stay read-only.
	Enabled            bool          `mapstructure:"enabled"`
	AllowLocalNetworks bool          `mapstructure:"allow_local_networks"`
	MinInterval        time.Duration `mapstructure:"min_interval"`
	DefaultInterval    time.Duration `mapstructure:"default_interval"`
	// MaxConcurrent caps syncs per instance, not across instances.
	MaxConcurrent int           `mapstructure:"max_concurrent"`
	Timeout       time.Duration `mapstructure:"timeout"`
}

func (m MirrorConfig) validate() error {
	switch {
	case m.MinInterval <= 0:
		return fmt.Errorf("mirror.min_interval must be positive, got %s", m.MinInterval)
	case m.DefaultInterval < m.MinInterval || m.DefaultInterval > MaxMirrorInterval:
		return fmt.Errorf("mirror.default_interval must be between mirror.min_interval (%s) and %s, got %s", m.MinInterval, MaxMirrorInterval, m.DefaultInterval)
	case m.MaxConcurrent < 1:
		return fmt.Errorf("mirror.max_concurrent must be at least 1, got %d", m.MaxConcurrent)
	case m.Timeout <= 0:
		return fmt.Errorf("mirror.timeout must be positive, got %s", m.Timeout)
	}
	return nil
}

// SecretScanningConfig holds secret scanning settings. Scanning always runs; PushProtection only decides whether a
// match refuses the push.
type SecretScanningConfig struct {
	PushProtection bool          `mapstructure:"push_protection"`
	MaxBlobBytes   int           `mapstructure:"max_blob_bytes"`
	PushTimeout    time.Duration `mapstructure:"push_timeout"`
	MaxBlobs       int           `mapstructure:"max_blobs"`

	BackfillTimeout  time.Duration `mapstructure:"backfill_timeout"`
	BackfillMaxBlobs int           `mapstructure:"backfill_max_blobs"`
}

func (c SecretScanningConfig) validate() error {
	switch {
	case c.MaxBlobBytes < 1:
		return fmt.Errorf("secret_scanning.max_blob_bytes must be at least 1, got %d", c.MaxBlobBytes)
	case c.PushTimeout <= 0:
		return fmt.Errorf("secret_scanning.push_timeout must be positive, got %s", c.PushTimeout)
	case c.MaxBlobs < 1:
		return fmt.Errorf("secret_scanning.max_blobs must be at least 1, got %d", c.MaxBlobs)
	case c.BackfillTimeout <= 0:
		return fmt.Errorf("secret_scanning.backfill_timeout must be positive, got %s", c.BackfillTimeout)
	case c.BackfillMaxBlobs < 1:
		return fmt.Errorf("secret_scanning.backfill_max_blobs must be at least 1, got %d", c.BackfillMaxBlobs)
	}
	return nil
}

// CIConfig holds the limits on workflow Runs. Enabled false hides CI and creates no Runs.
type CIConfig struct {
	Enabled                  bool          `mapstructure:"enabled"`
	MaxJobsPerRun            int           `mapstructure:"max_jobs_per_run"`
	MaxStepsPerRun           int           `mapstructure:"max_steps_per_run"`
	MaxQueuedRunsPerRepo     int           `mapstructure:"max_queued_runs_per_repo"`
	MaxConcurrentRunsPerRepo int           `mapstructure:"max_concurrent_runs_per_repo"`
	MaxJobMinutes            int           `mapstructure:"max_job_minutes"`
	MaxLogBytes              int64         `mapstructure:"max_log_bytes"`
	MaxArtifactBytes         int64         `mapstructure:"max_artifact_bytes"`
	MaxArtifactsPerRun       int           `mapstructure:"max_artifacts_per_run"`
	LogRetention             time.Duration `mapstructure:"log_retention"`
	ArtifactRetention        time.Duration `mapstructure:"artifact_retention"`
}

// DefaultCI is the CI configuration a fresh install gets.
func DefaultCI() CIConfig {
	return CIConfig{Enabled: true, MaxJobsPerRun: 50, MaxStepsPerRun: 200, MaxQueuedRunsPerRepo: 20,
		MaxConcurrentRunsPerRepo: 5, MaxJobMinutes: 360, MaxLogBytes: 20 << 20, MaxArtifactBytes: 100 << 20,
		MaxArtifactsPerRun: 10, LogRetention: 30 * 24 * time.Hour, ArtifactRetention: 30 * 24 * time.Hour}
}

func (c CIConfig) validate() error {
	for _, l := range []struct {
		key string
		v   int
	}{
		{"ci.max_jobs_per_run", c.MaxJobsPerRun}, {"ci.max_steps_per_run", c.MaxStepsPerRun},
		{"ci.max_queued_runs_per_repo", c.MaxQueuedRunsPerRepo}, {"ci.max_concurrent_runs_per_repo", c.MaxConcurrentRunsPerRepo},
		{"ci.max_job_minutes", c.MaxJobMinutes}, {"ci.max_artifacts_per_run", c.MaxArtifactsPerRun},
	} {
		if l.v < 1 {
			return fmt.Errorf("%s must be at least 1, got %d", l.key, l.v)
		}
	}
	for _, l := range []struct {
		key string
		v   int64
	}{{"ci.max_log_bytes", c.MaxLogBytes}, {"ci.max_artifact_bytes", c.MaxArtifactBytes},
		{"ci.log_retention", int64(c.LogRetention)}, {"ci.artifact_retention", int64(c.ArtifactRetention)}} {
		if l.v < 1 {
			return fmt.Errorf("%s must be at least 1, got %d", l.key, l.v)
		}
	}
	return nil
}

// RegistryConfig holds the OCI registry's switches and per-user upload limits. Enabled false makes /v2 answer 404.
type RegistryConfig struct {
	Enabled                 bool          `mapstructure:"enabled"`
	MaxBlobBytes            int64         `mapstructure:"max_blob_bytes"`
	MaxSessionsPerUser      int           `mapstructure:"max_sessions_per_user"`
	MaxInflightBytesPerUser int64         `mapstructure:"max_inflight_bytes_per_user"`
	MaxPendingPerUser       int           `mapstructure:"max_pending_per_user"`
	UploadTTL               time.Duration `mapstructure:"upload_ttl"`
	GCGrace                 time.Duration `mapstructure:"gc_grace"`
}

func (c RegistryConfig) validate() error {
	for _, l := range []struct {
		key string
		v   int64
	}{
		{"registry.max_blob_bytes", c.MaxBlobBytes}, {"registry.max_sessions_per_user", int64(c.MaxSessionsPerUser)},
		{"registry.max_inflight_bytes_per_user", c.MaxInflightBytesPerUser},
		{"registry.max_pending_per_user", int64(c.MaxPendingPerUser)},
		{"registry.upload_ttl", int64(c.UploadTTL)}, {"registry.gc_grace", int64(c.GCGrace)},
	} {
		if l.v < 1 {
			return fmt.Errorf("%s must be at least 1, got %d", l.key, l.v)
		}
	}
	return nil
}

// LFSConfig holds the Git LFS switches. Enabled false makes every LFS endpoint answer 404.
type LFSConfig struct {
	Enabled        bool          `mapstructure:"enabled"`
	MaxObjectBytes int64         `mapstructure:"max_object_bytes"`
	GCGrace        time.Duration `mapstructure:"gc_grace"`
	// VerifyPointersOnPush refuses a push whose new LFS pointers name objects the repository doesn't link.
	VerifyPointersOnPush bool `mapstructure:"verify_pointers_on_push"`
	// PushCheckMaxBlobs bounds the small blobs one push's check reads; past it the rest go unchecked. 0 is no bound.
	PushCheckMaxBlobs int `mapstructure:"push_check_max_blobs"`
	// PruneUnreferenced lets the daily sweep unlink objects no ref's history points to.
	PruneUnreferenced bool `mapstructure:"prune_unreferenced"`
}

func (c LFSConfig) validate() error {
	for _, l := range []struct {
		key string
		v   int64
	}{{"lfs.max_object_bytes", c.MaxObjectBytes}, {"lfs.gc_grace", int64(c.GCGrace)}} {
		if l.v < 1 {
			return fmt.Errorf("%s must be at least 1, got %d", l.key, l.v)
		}
	}
	if c.PushCheckMaxBlobs < 0 {
		return fmt.Errorf("lfs.push_check_max_blobs must be 0 or more, got %d", c.PushCheckMaxBlobs)
	}
	return nil
}

// PackagesConfig holds limits on generic package files.
type PackagesConfig struct {
	MaxFileBytes int64 `mapstructure:"max_file_bytes"`
}

func (c PackagesConfig) validate() error {
	if c.MaxFileBytes < 1 {
		return fmt.Errorf("packages.max_file_bytes must be at least 1, got %d", c.MaxFileBytes)
	}
	return nil
}

// ReleaseConfig holds release-asset limits.
type ReleaseConfig struct {
	MaxAssetBytes int64 `mapstructure:"max_asset_bytes"`
	MaxAssets     int   `mapstructure:"max_assets"`
}

func (c ReleaseConfig) validate() error {
	switch {
	case c.MaxAssetBytes < 1:
		return fmt.Errorf("release.max_asset_bytes must be at least 1, got %d", c.MaxAssetBytes)
	case c.MaxAssets < 1:
		return fmt.Errorf("release.max_assets must be at least 1, got %d", c.MaxAssets)
	}
	return nil
}

// SecurityConfig holds keys for secrets stored at rest.
type SecurityConfig struct {
	// Losing or changing it makes every stored mirror credential and the instance signing key unreadable.
	SecretKey string `mapstructure:"secret_key"`
}

func (s SecurityConfig) validate() error {
	if n := len(s.SecretKey); n > 0 && n < secretbox.MinKeyLen {
		return fmt.Errorf("security.secret_key must be at least %d bytes, got %d", secretbox.MinKeyLen, n)
	}
	return nil
}

// OAuthConfig holds Google OAuth provider settings.
type OAuthConfig struct {
	GoogleClientID     string `mapstructure:"google_client_id"`
	GoogleClientSecret string `mapstructure:"google_client_secret"`
	GoogleRedirectURL  string `mapstructure:"google_redirect_url"`
}

// SMTPConfig holds outgoing SMTP email settings.
type SMTPConfig struct {
	Host     string `mapstructure:"host"`
	Port     int    `mapstructure:"port"`
	Username string `mapstructure:"username"`
	Password string `mapstructure:"password"`
	From     string `mapstructure:"from"`
	TLS      bool   `mapstructure:"tls"`
}

// Load reads config from cfgFile (or config.yaml in the current directory) and applies CZ_ env overrides.
func Load(cfgFile string) (*Config, error) {
	v := viper.New()

	// Defaults
	v.SetDefault("server.port", 8080)
	v.SetDefault("server.host", "0.0.0.0")
	v.SetDefault("server.base_url", "http://localhost:8080")
	v.SetDefault("server.read_timeout", "15s")
	v.SetDefault("server.write_timeout", "15s")
	v.SetDefault("server.trusted_proxies", []string{})
	v.SetDefault("database.dsn", "postgres://cloudzilla:cloudzilla@localhost:5432/cloudzilla?sslmode=disable")
	v.SetDefault("database.max_open_conns", 10)
	v.SetDefault("database.max_idle_conns", 5)
	v.SetDefault("database.auto_migrate", false)
	v.SetDefault("auth.jwt_secret", DevJWTSecret)
	v.SetDefault("auth.jwt_expiry", "24h")
	v.SetDefault("auth.cookie_name", "cz_token")
	v.SetDefault("auth.cookie_secure", "auto")
	v.SetDefault("auth.allow_insecure_jwt_secret", false)
	v.SetDefault("auth.admin_mode_ttl", "1h")
	v.SetDefault("git.repos_root", "./git-repos")
	v.SetDefault("git.ssh_port", 2222)
	v.SetDefault("git.ssh_host_key", "./cloudzilla_host_key")
	v.SetDefault("git.max_pack_bytes", int64(2)<<30)
	v.SetDefault("git.ssh_max_session", "2h")
	v.SetDefault("oauth.google_client_id", "")
	v.SetDefault("oauth.google_client_secret", "")
	v.SetDefault("oauth.google_redirect_url", "http://localhost:8080/auth/google/callback")
	v.SetDefault("smtp.host", "")
	v.SetDefault("smtp.port", 587)
	v.SetDefault("smtp.username", "")
	v.SetDefault("smtp.password", "")
	v.SetDefault("smtp.from", "noreply@localhost")
	v.SetDefault("smtp.tls", false)
	v.SetDefault("import.allow_local_networks", false)
	v.SetDefault("import.timeout", "30m")
	v.SetDefault("storage.backend", "local")
	v.SetDefault("storage.local.root", "./storage")
	v.SetDefault("storage.s3.endpoint", "")
	v.SetDefault("storage.s3.region", "us-east-1")
	v.SetDefault("storage.s3.bucket", "")
	v.SetDefault("storage.s3.access_key_id", "")
	v.SetDefault("storage.s3.secret_access_key", "")
	v.SetDefault("storage.s3.path_style", false)
	v.SetDefault("storage.s3.prefix", "")
	v.SetDefault("webhook.allow_local_networks", false)
	v.SetDefault("security.secret_key", "")
	v.SetDefault("mirror.enabled", true)
	v.SetDefault("mirror.allow_local_networks", false)
	v.SetDefault("mirror.min_interval", "10m")
	v.SetDefault("mirror.default_interval", "8h")
	v.SetDefault("mirror.max_concurrent", 3)
	v.SetDefault("mirror.timeout", "30m")
	v.SetDefault("secret_scanning.backfill_timeout", "5m")
	v.SetDefault("secret_scanning.backfill_max_blobs", 200000)
	v.SetDefault("secret_scanning.push_protection", true)
	v.SetDefault("secret_scanning.max_blob_bytes", 1<<20)
	v.SetDefault("secret_scanning.push_timeout", "10s")
	v.SetDefault("secret_scanning.max_blobs", 5000)
	v.SetDefault("ci.enabled", true)
	v.SetDefault("ci.max_jobs_per_run", 50)
	v.SetDefault("ci.max_steps_per_run", 200)
	v.SetDefault("ci.max_queued_runs_per_repo", 20)
	v.SetDefault("ci.max_concurrent_runs_per_repo", 5)
	v.SetDefault("ci.max_job_minutes", 360)
	v.SetDefault("ci.max_log_bytes", int64(20<<20))
	v.SetDefault("ci.max_artifact_bytes", int64(100<<20))
	v.SetDefault("ci.max_artifacts_per_run", 10)
	v.SetDefault("ci.log_retention", 30*24*time.Hour)
	v.SetDefault("ci.artifact_retention", 30*24*time.Hour)
	v.SetDefault("registry.enabled", true)
	v.SetDefault("registry.max_blob_bytes", int64(5)<<30)
	v.SetDefault("registry.max_sessions_per_user", 10)
	v.SetDefault("registry.max_inflight_bytes_per_user", int64(10)<<30)
	v.SetDefault("registry.max_pending_per_user", 20)
	v.SetDefault("registry.upload_ttl", 24*time.Hour)
	v.SetDefault("registry.gc_grace", 24*time.Hour)
	v.SetDefault("lfs.enabled", true)
	// 5 GiB is the most one S3 PutObject takes.
	v.SetDefault("lfs.max_object_bytes", int64(5)<<30)
	v.SetDefault("lfs.gc_grace", 24*time.Hour)
	v.SetDefault("lfs.verify_pointers_on_push", true)
	v.SetDefault("lfs.push_check_max_blobs", 10000)
	v.SetDefault("lfs.prune_unreferenced", false)
	v.SetDefault("packages.max_file_bytes", int64(512<<20))
	v.SetDefault("release.max_asset_bytes", int64(512<<20))
	v.SetDefault("release.max_assets", 20)
	v.SetDefault("metrics.listen_addr", "")
	v.SetDefault("retention.webhook_deliveries", 30*24*time.Hour)
	v.SetDefault("retention.read_notifications", 90*24*time.Hour)
	v.SetDefault("advisories.stale_after", 30*24*time.Hour)
	v.SetDefault("advisories.external_links", true)
	for mgr, base := range DefaultRegistryURLs {
		v.SetDefault("advisories.registry_urls."+mgr, base)
	}
	v.SetDefault("quota.user.repos", 0)
	v.SetDefault("quota.user.storage_bytes", int64(0))
	v.SetDefault("quota.org.repos", 0)
	v.SetDefault("quota.org.storage_bytes", int64(0))
	v.SetDefault("quota.user.package_bytes", int64(0))
	v.SetDefault("quota.org.package_bytes", int64(0))
	v.SetDefault("quota.user.lfs_bytes", int64(0))
	v.SetDefault("quota.org.lfs_bytes", int64(0))
	v.SetDefault("rate_limit.enabled", true)
	v.SetDefault("rate_limit.window", "1h")
	v.SetDefault("rate_limit.core.authenticated", 5000)
	v.SetDefault("rate_limit.core.anonymous", 1000)
	v.SetDefault("rate_limit.git.authenticated", 1000)
	v.SetDefault("rate_limit.git.anonymous", 200)
	v.SetDefault("rate_limit.archive.authenticated", 100)
	v.SetDefault("rate_limit.archive.anonymous", 20)
	v.SetDefault("rate_limit.search.authenticated", 600)
	v.SetDefault("rate_limit.search.anonymous", 60)
	v.SetDefault("rate_limit.registry.authenticated", 20000)
	v.SetDefault("rate_limit.registry.anonymous", 2000)
	v.SetDefault("rate_limit.lfs.authenticated", 20000)
	v.SetDefault("rate_limit.lfs.anonymous", 2000)

	// Env overrides
	v.SetEnvPrefix("CZ")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

	if cfgFile != "" {
		v.SetConfigFile(cfgFile)
	} else {
		v.SetConfigName("config")
		v.SetConfigType("yaml")
		v.AddConfigPath(".")
	}

	if err := v.ReadInConfig(); err != nil {
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			return nil, err
		}
	}

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, err
	}
	if err := cfg.Server.validate(); err != nil {
		return nil, err
	}
	var err error
	if cfg.Auth.CookieSecure, err = resolveCookieSecure(cfg.Auth.CookieSecureSetting, cfg.Server.IsHTTPS()); err != nil {
		return nil, err
	}
	if err := cfg.RateLimit.validate(); err != nil {
		return nil, err
	}
	if err := cfg.Quota.validate(); err != nil {
		return nil, err
	}
	if err := cfg.Security.validate(); err != nil {
		return nil, err
	}
	if err := cfg.Mirror.validate(); err != nil {
		return nil, err
	}
	if err := cfg.Release.validate(); err != nil {
		return nil, err
	}
	if err := cfg.CI.validate(); err != nil {
		return nil, err
	}
	if err := cfg.Registry.validate(); err != nil {
		return nil, err
	}
	if err := cfg.LFS.validate(); err != nil {
		return nil, err
	}
	if err := cfg.Packages.validate(); err != nil {
		return nil, err
	}
	if err := cfg.SecretScanning.validate(); err != nil {
		return nil, err
	}
	if err := cfg.Retention.validate(); err != nil {
		return nil, err
	}
	if err := cfg.Advisories.validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (s ServerConfig) validate() error {
	u, err := url.Parse(s.BaseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("server.base_url must be an absolute http or https URL, got %q", s.BaseURL)
	}
	return nil
}

// IsHTTPS reports whether base_url is an https URL.
func (s ServerConfig) IsHTTPS() bool {
	u, err := url.Parse(s.BaseURL)
	return err == nil && u.Scheme == "https"
}

func resolveCookieSecure(setting string, secureBaseURL bool) (bool, error) {
	switch s := strings.ToLower(strings.TrimSpace(setting)); s {
	case "", "auto":
		return secureBaseURL, nil
	default:
		b, err := strconv.ParseBool(s)
		if err != nil {
			return false, fmt.Errorf("auth.cookie_secure must be auto, true or false, got %q", setting)
		}
		return b, nil
	}
}
