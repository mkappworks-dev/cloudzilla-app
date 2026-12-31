package config_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
)

func TestLoad_TrustedProxiesFromEnv(t *testing.T) {
	t.Setenv("CZ_SERVER_TRUSTED_PROXIES", "10.0.0.0/8,192.168.1.7")

	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if want := []string{"10.0.0.0/8", "192.168.1.7"}; !slices.Equal(cfg.Server.TrustedProxies, want) {
		t.Errorf("want %v, got %v", want, cfg.Server.TrustedProxies)
	}
}

func TestLoad_ImportDefaultsAndEnv(t *testing.T) {
	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Import.AllowLocalNetworks || cfg.Import.Timeout != 30*time.Minute {
		t.Errorf("defaults: want allow_local_networks=false timeout=30m, got %+v", cfg.Import)
	}

	t.Setenv("CZ_IMPORT_ALLOW_LOCAL_NETWORKS", "true")
	t.Setenv("CZ_IMPORT_TIMEOUT", "5m")
	cfg, err = config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.Import.AllowLocalNetworks || cfg.Import.Timeout != 5*time.Minute {
		t.Errorf("env: want allow_local_networks=true timeout=5m, got %+v", cfg.Import)
	}
}

func TestLoad_RateLimitDefaults(t *testing.T) {
	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := config.RateLimitConfig{
		Enabled:  true,
		Window:   time.Hour,
		Core:     config.RateBudget{Authenticated: 5000, Anonymous: 1000},
		Git:      config.RateBudget{Authenticated: 1000, Anonymous: 200},
		Archive:  config.RateBudget{Authenticated: 100, Anonymous: 20},
		Search:   config.RateBudget{Authenticated: 600, Anonymous: 60},
		Registry: config.RateBudget{Authenticated: 20000, Anonymous: 2000},
		LFS:      config.RateBudget{Authenticated: 20000, Anonymous: 2000},
		SCIM:     config.RateBudget{Authenticated: 50000, Anonymous: 200},
	}
	if cfg.RateLimit != want {
		t.Errorf("want %+v, got %+v", want, cfg.RateLimit)
	}
}

func TestLoad_RateLimitFromEnv(t *testing.T) {
	env := map[string]string{
		"CZ_RATE_LIMIT_ENABLED":                "false",
		"CZ_RATE_LIMIT_WINDOW":                 "10m",
		"CZ_RATE_LIMIT_CORE_AUTHENTICATED":     "1",
		"CZ_RATE_LIMIT_CORE_ANONYMOUS":         "2",
		"CZ_RATE_LIMIT_GIT_AUTHENTICATED":      "3",
		"CZ_RATE_LIMIT_GIT_ANONYMOUS":          "4",
		"CZ_RATE_LIMIT_ARCHIVE_AUTHENTICATED":  "5",
		"CZ_RATE_LIMIT_ARCHIVE_ANONYMOUS":      "6",
		"CZ_RATE_LIMIT_SEARCH_AUTHENTICATED":   "7",
		"CZ_RATE_LIMIT_SEARCH_ANONYMOUS":       "0",
		"CZ_RATE_LIMIT_REGISTRY_AUTHENTICATED": "8",
		"CZ_RATE_LIMIT_REGISTRY_ANONYMOUS":     "9",
		"CZ_RATE_LIMIT_LFS_AUTHENTICATED":      "10",
		"CZ_RATE_LIMIT_LFS_ANONYMOUS":          "11",
		"CZ_RATE_LIMIT_SCIM_AUTHENTICATED":     "12",
		"CZ_RATE_LIMIT_SCIM_ANONYMOUS":         "13",
	}
	for k, v := range env {
		t.Setenv(k, v)
	}
	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := config.RateLimitConfig{
		Window:   10 * time.Minute,
		Core:     config.RateBudget{Authenticated: 1, Anonymous: 2},
		Git:      config.RateBudget{Authenticated: 3, Anonymous: 4},
		Archive:  config.RateBudget{Authenticated: 5, Anonymous: 6},
		Search:   config.RateBudget{Authenticated: 7, Anonymous: 0},
		Registry: config.RateBudget{Authenticated: 8, Anonymous: 9},
		LFS:      config.RateBudget{Authenticated: 10, Anonymous: 11},
		SCIM:     config.RateBudget{Authenticated: 12, Anonymous: 13},
	}
	if cfg.RateLimit != want {
		t.Errorf("want %+v, got %+v", want, cfg.RateLimit)
	}
}

func TestLoad_RateLimitFromYAML(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	yaml := "rate_limit:\n  window: 30m\n  git:\n    anonymous: 50\n"
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.RateLimit.Window != 30*time.Minute || cfg.RateLimit.Git.Anonymous != 50 || cfg.RateLimit.Git.Authenticated != 1000 {
		t.Errorf("want window 30m, git anonymous 50 and the default git authenticated budget, got %+v", cfg.RateLimit)
	}
}

func TestLoad_RateLimitRejectsBadValues(t *testing.T) {
	for _, tc := range []struct{ env, value string }{
		{"CZ_RATE_LIMIT_CORE_ANONYMOUS", "-1"},
		{"CZ_RATE_LIMIT_SEARCH_AUTHENTICATED", "-5"},
		{"CZ_RATE_LIMIT_WINDOW", "0s"},
	} {
		t.Run(tc.env, func(t *testing.T) {
			t.Setenv(tc.env, tc.value)
			if _, err := config.Load(""); err == nil {
				t.Errorf("%s=%s: want a startup error", tc.env, tc.value)
			}
		})
	}
}

func TestLoad_RateLimitDisabledSkipsValidation(t *testing.T) {
	t.Setenv("CZ_RATE_LIMIT_ENABLED", "false")
	t.Setenv("CZ_RATE_LIMIT_WINDOW", "0s")
	if _, err := config.Load(""); err != nil {
		t.Errorf("a disabled limiter's settings don't matter; got %v", err)
	}
}

func TestLoad_QuotaDefaultsToUnlimited(t *testing.T) {
	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Quota != (config.QuotaConfig{}) {
		t.Errorf("want every quota at 0, got %+v", cfg.Quota)
	}
}

func TestLoad_QuotaFromEnv(t *testing.T) {
	t.Setenv("CZ_QUOTA_USER_REPOS", "50")
	t.Setenv("CZ_QUOTA_USER_STORAGE_BYTES", "10737418240")
	t.Setenv("CZ_QUOTA_ORG_REPOS", "200")
	t.Setenv("CZ_QUOTA_ORG_STORAGE_BYTES", "107374182400")
	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := config.QuotaConfig{
		User: config.QuotaLimits{Repos: 50, StorageBytes: 10 << 30},
		Org:  config.QuotaLimits{Repos: 200, StorageBytes: 100 << 30},
	}
	if cfg.Quota != want {
		t.Errorf("want %+v, got %+v", want, cfg.Quota)
	}
}

func TestLoad_QuotaFromYAML(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("quota:\n  org:\n    repos: 7\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Quota.Org.Repos != 7 || cfg.Quota.User.Repos != 0 {
		t.Errorf("want org repos 7 and user repos 0, got %+v", cfg.Quota)
	}
}

func TestLoad_QuotaRejectsNegativeValues(t *testing.T) {
	for _, env := range []string{
		"CZ_QUOTA_USER_REPOS", "CZ_QUOTA_USER_STORAGE_BYTES", "CZ_QUOTA_ORG_REPOS", "CZ_QUOTA_ORG_STORAGE_BYTES",
	} {
		t.Run(env, func(t *testing.T) {
			t.Setenv(env, "-1")
			if _, err := config.Load(""); err == nil {
				t.Errorf("%s=-1: want a startup error", env)
			}
		})
	}
}

func TestLoad_WebhookDefaultsAndEnv(t *testing.T) {
	t.Setenv("CZ_IMPORT_ALLOW_LOCAL_NETWORKS", "true")
	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Webhook.AllowLocalNetworks {
		t.Error("defaults: webhook.allow_local_networks must stay false when only imports allow local networks")
	}

	t.Setenv("CZ_WEBHOOK_ALLOW_LOCAL_NETWORKS", "true")
	cfg, err = config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.Webhook.AllowLocalNetworks {
		t.Error("env: want webhook.allow_local_networks=true")
	}
}

func TestLoad_StorageDefaultsAndEnv(t *testing.T) {
	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Storage.Backend != "local" || cfg.Storage.Local.Root != "./storage" || cfg.Storage.S3.Region != "us-east-1" {
		t.Errorf("defaults: got %+v", cfg.Storage)
	}

	t.Setenv("CZ_STORAGE_BACKEND", "s3")
	t.Setenv("CZ_STORAGE_S3_ENDPOINT", "http://localhost:7070")
	t.Setenv("CZ_STORAGE_S3_BUCKET", "avatars")
	t.Setenv("CZ_STORAGE_S3_PATH_STYLE", "true")
	t.Setenv("CZ_STORAGE_S3_PREFIX", "prod")
	cfg, err = config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	s3 := cfg.Storage.S3
	if cfg.Storage.Backend != "s3" || s3.Endpoint != "http://localhost:7070" || s3.Bucket != "avatars" || !s3.PathStyle || s3.Prefix != "prod" {
		t.Errorf("env: got %+v", cfg.Storage)
	}
}

func TestLoad_SecretKey(t *testing.T) {
	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Security.SecretKey != "" {
		t.Errorf("default secret_key = %q, want empty", cfg.Security.SecretKey)
	}

	t.Setenv("CZ_SECURITY_SECRET_KEY", "0123456789abcdef0123456789abcdef")
	if cfg, err = config.Load(""); err != nil || cfg.Security.SecretKey != "0123456789abcdef0123456789abcdef" {
		t.Errorf("env: got %v, %v", cfg, err)
	}

	t.Setenv("CZ_SECURITY_SECRET_KEY", "too-short")
	_, err = config.Load("")
	if err == nil || !strings.Contains(err.Error(), "security.secret_key") || strings.Contains(err.Error(), "too-short") {
		t.Errorf("short key: err = %v, want one naming security.secret_key without the value", err)
	}
}

func TestLoad_MirrorDefaultsAndEnv(t *testing.T) {
	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := config.MirrorConfig{Enabled: true, MinInterval: 10 * time.Minute, DefaultInterval: 8 * time.Hour, MaxConcurrent: 3, Timeout: 30 * time.Minute}
	if cfg.Mirror != want {
		t.Errorf("defaults = %+v, want %+v", cfg.Mirror, want)
	}

	t.Setenv("CZ_MIRROR_ENABLED", "false")
	t.Setenv("CZ_MIRROR_ALLOW_LOCAL_NETWORKS", "true")
	t.Setenv("CZ_MIRROR_MIN_INTERVAL", "1m")
	t.Setenv("CZ_MIRROR_DEFAULT_INTERVAL", "1h")
	t.Setenv("CZ_MIRROR_MAX_CONCURRENT", "1")
	t.Setenv("CZ_MIRROR_TIMEOUT", "5m")
	cfg, err = config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want = config.MirrorConfig{AllowLocalNetworks: true, MinInterval: time.Minute, DefaultInterval: time.Hour, MaxConcurrent: 1, Timeout: 5 * time.Minute}
	if cfg.Mirror != want {
		t.Errorf("env = %+v, want %+v", cfg.Mirror, want)
	}
}

func TestLoad_MirrorInvalid(t *testing.T) {
	for _, tc := range []struct{ env, value, wantKey string }{
		{"CZ_MIRROR_MIN_INTERVAL", "0s", "mirror.min_interval"},
		{"CZ_MIRROR_MIN_INTERVAL", "9h", "mirror.default_interval"},
		{"CZ_MIRROR_DEFAULT_INTERVAL", "800h", "mirror.default_interval"},
		{"CZ_MIRROR_MAX_CONCURRENT", "0", "mirror.max_concurrent"},
		{"CZ_MIRROR_TIMEOUT", "0s", "mirror.timeout"},
	} {
		t.Run(tc.env+"="+tc.value, func(t *testing.T) {
			t.Setenv(tc.env, tc.value)
			_, err := config.Load("")
			if err == nil || !strings.Contains(err.Error(), tc.wantKey) {
				t.Errorf("err = %v, want one naming %s", err, tc.wantKey)
			}
		})
	}
}

func TestLoad_ReleaseDefaultsAndEnv(t *testing.T) {
	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if want := (config.ReleaseConfig{MaxAssetBytes: 512 << 20, MaxAssets: 20}); cfg.Release != want {
		t.Errorf("defaults = %+v, want %+v", cfg.Release, want)
	}

	t.Setenv("CZ_RELEASE_MAX_ASSET_BYTES", "1048576")
	t.Setenv("CZ_RELEASE_MAX_ASSETS", "5")
	cfg, err = config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if want := (config.ReleaseConfig{MaxAssetBytes: 1 << 20, MaxAssets: 5}); cfg.Release != want {
		t.Errorf("env = %+v, want %+v", cfg.Release, want)
	}
}

func TestLoad_ReleaseInvalid(t *testing.T) {
	for _, tc := range []struct{ env, wantKey string }{
		{"CZ_RELEASE_MAX_ASSET_BYTES", "release.max_asset_bytes"},
		{"CZ_RELEASE_MAX_ASSETS", "release.max_assets"},
	} {
		t.Run(tc.env, func(t *testing.T) {
			t.Setenv(tc.env, "0")
			_, err := config.Load("")
			if err == nil || !strings.Contains(err.Error(), tc.wantKey) {
				t.Errorf("err = %v, want one naming %s", err, tc.wantKey)
			}
		})
	}
}

func TestLoad_SecretScanningDefaultsAndEnv(t *testing.T) {
	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := config.SecretScanningConfig{PushProtection: true, MaxBlobBytes: 1 << 20, PushTimeout: 10 * time.Second, MaxBlobs: 5000,
		BackfillTimeout: 5 * time.Minute, BackfillMaxBlobs: 200000}
	if cfg.SecretScanning != want {
		t.Errorf("defaults = %+v, want %+v", cfg.SecretScanning, want)
	}

	t.Setenv("CZ_SECRET_SCANNING_PUSH_PROTECTION", "false")
	t.Setenv("CZ_SECRET_SCANNING_MAX_BLOB_BYTES", "2048")
	t.Setenv("CZ_SECRET_SCANNING_PUSH_TIMEOUT", "3s")
	t.Setenv("CZ_SECRET_SCANNING_MAX_BLOBS", "10")
	cfg, err = config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want = config.SecretScanningConfig{MaxBlobBytes: 2048, PushTimeout: 3 * time.Second, MaxBlobs: 10,
		BackfillTimeout: 5 * time.Minute, BackfillMaxBlobs: 200000}
	if cfg.SecretScanning != want {
		t.Errorf("env = %+v, want %+v", cfg.SecretScanning, want)
	}
}

func TestLoad_SecretScanningInvalid(t *testing.T) {
	for _, tc := range []struct{ env, value, wantKey string }{
		{"CZ_SECRET_SCANNING_MAX_BLOB_BYTES", "0", "secret_scanning.max_blob_bytes"},
		{"CZ_SECRET_SCANNING_PUSH_TIMEOUT", "0s", "secret_scanning.push_timeout"},
		{"CZ_SECRET_SCANNING_MAX_BLOBS", "0", "secret_scanning.max_blobs"},
	} {
		t.Run(tc.env+"="+tc.value, func(t *testing.T) {
			t.Setenv(tc.env, tc.value)
			_, err := config.Load("")
			if err == nil || !strings.Contains(err.Error(), tc.wantKey) {
				t.Errorf("err = %v, want one naming %s", err, tc.wantKey)
			}
		})
	}
}

func TestLoad_RegistryDefaultsAndEnv(t *testing.T) {
	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := config.RegistryConfig{
		Enabled: true, MaxBlobBytes: 5 << 30, MaxSessionsPerUser: 10, MaxInflightBytesPerUser: 10 << 30,
		MaxPendingPerUser: 20, UploadTTL: 24 * time.Hour, GCGrace: 24 * time.Hour,
	}
	if cfg.Registry != want {
		t.Errorf("defaults = %+v, want %+v", cfg.Registry, want)
	}
	if cfg.Packages != (config.PackagesConfig{MaxFileBytes: 512 << 20}) {
		t.Errorf("packages defaults = %+v", cfg.Packages)
	}

	for k, v := range map[string]string{
		"CZ_REGISTRY_ENABLED": "false", "CZ_REGISTRY_MAX_BLOB_BYTES": "1000", "CZ_REGISTRY_MAX_SESSIONS_PER_USER": "2",
		"CZ_REGISTRY_MAX_INFLIGHT_BYTES_PER_USER": "5000", "CZ_REGISTRY_MAX_PENDING_PER_USER": "3",
		"CZ_REGISTRY_UPLOAD_TTL": "2h", "CZ_REGISTRY_GC_GRACE": "30m", "CZ_PACKAGES_MAX_FILE_BYTES": "99",
	} {
		t.Setenv(k, v)
	}
	cfg, err = config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want = config.RegistryConfig{
		Enabled: false, MaxBlobBytes: 1000, MaxSessionsPerUser: 2, MaxInflightBytesPerUser: 5000,
		MaxPendingPerUser: 3, UploadTTL: 2 * time.Hour, GCGrace: 30 * time.Minute,
	}
	if cfg.Registry != want || cfg.Packages.MaxFileBytes != 99 {
		t.Errorf("env = %+v %+v, want %+v and 99", cfg.Registry, cfg.Packages, want)
	}
}

func TestLoad_RegistryInvalid(t *testing.T) {
	for _, tc := range []struct{ env, wantKey string }{
		{"CZ_REGISTRY_MAX_BLOB_BYTES", "registry.max_blob_bytes"},
		{"CZ_REGISTRY_MAX_SESSIONS_PER_USER", "registry.max_sessions_per_user"},
		{"CZ_REGISTRY_MAX_INFLIGHT_BYTES_PER_USER", "registry.max_inflight_bytes_per_user"},
		{"CZ_REGISTRY_MAX_PENDING_PER_USER", "registry.max_pending_per_user"},
		{"CZ_REGISTRY_UPLOAD_TTL", "registry.upload_ttl"},
		{"CZ_REGISTRY_GC_GRACE", "registry.gc_grace"},
		{"CZ_PACKAGES_MAX_FILE_BYTES", "packages.max_file_bytes"},
	} {
		for _, bad := range []string{"0", "-1"} {
			t.Run(tc.env+"="+bad, func(t *testing.T) {
				t.Setenv(tc.env, bad)
				_, err := config.Load("")
				if err == nil || !strings.Contains(err.Error(), tc.wantKey) {
					t.Errorf("err = %v, want one naming %s", err, tc.wantKey)
				}
			})
		}
	}
}

func TestLoad_PackageQuotaAndRegistryRateLimit(t *testing.T) {
	t.Setenv("CZ_QUOTA_USER_PACKAGE_BYTES", "100")
	t.Setenv("CZ_QUOTA_ORG_PACKAGE_BYTES", "200")
	t.Setenv("CZ_RATE_LIMIT_REGISTRY_ANONYMOUS", "7")
	t.Setenv("CZ_RATE_LIMIT_REGISTRY_AUTHENTICATED", "70")
	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Quota.User.PackageBytes != 100 || cfg.Quota.Org.PackageBytes != 200 {
		t.Errorf("quota = %+v", cfg.Quota)
	}
	if cfg.RateLimit.Registry != (config.RateBudget{Authenticated: 70, Anonymous: 7}) {
		t.Errorf("registry budget = %+v", cfg.RateLimit.Registry)
	}

	for _, env := range []string{"CZ_QUOTA_USER_PACKAGE_BYTES", "CZ_QUOTA_ORG_PACKAGE_BYTES", "CZ_RATE_LIMIT_REGISTRY_ANONYMOUS", "CZ_RATE_LIMIT_REGISTRY_AUTHENTICATED"} {
		t.Run(env, func(t *testing.T) {
			t.Setenv(env, "-1")
			if _, err := config.Load(""); err == nil {
				t.Errorf("%s=-1: want a startup error", env)
			}
		})
	}
}

func TestCheckJWTSecret_RefusesKnownAndShortSecrets(t *testing.T) {
	for _, secret := range []string{
		config.DevJWTSecret,
		"change-me-in-production",
		"replace-with-a-long-random-string",
		"dev-secret-change-in-production",
		strings.Repeat("x", 31),
		"",
	} {
		a := config.AuthConfig{JWTSecret: secret}
		if err := a.CheckJWTSecret(); err == nil {
			t.Errorf("jwt_secret %q: want an error", secret)
		}
	}
}

func TestCheckJWTSecret_AcceptsALongUnknownSecret(t *testing.T) {
	a := config.AuthConfig{JWTSecret: strings.Repeat("k", 32)}
	if err := a.CheckJWTSecret(); err != nil {
		t.Errorf("want no error, got %v", err)
	}
}

func TestCheckJWTSecret_DevOptOut(t *testing.T) {
	t.Setenv("CZ_AUTH_ALLOW_INSECURE_JWT_SECRET", "true")
	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Auth.JWTSecret != config.DevJWTSecret {
		t.Fatalf("want the dev default secret, got %q", cfg.Auth.JWTSecret)
	}
	if err := cfg.Auth.CheckJWTSecret(); err != nil {
		t.Errorf("opt-out set: want no error, got %v", err)
	}
}

func TestLoad_CookieSecureFollowsBaseURL(t *testing.T) {
	for _, tc := range []struct {
		baseURL, setting string
		want             bool
	}{
		{"http://localhost:8080", "", false},
		{"https://git.example.com", "", true},
		{"https://git.example.com", "auto", true},
		{"http://git.example.com", "auto", false},
		{"https://git.example.com", "false", false},
		{"http://localhost:8080", "true", true},
	} {
		t.Run(tc.baseURL+"/"+tc.setting, func(t *testing.T) {
			t.Setenv("CZ_SERVER_BASE_URL", tc.baseURL)
			if tc.setting != "" {
				t.Setenv("CZ_AUTH_COOKIE_SECURE", tc.setting)
			}
			cfg, err := config.Load("")
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.Auth.CookieSecure != tc.want {
				t.Errorf("CookieSecure = %v, want %v", cfg.Auth.CookieSecure, tc.want)
			}
		})
	}
}

func TestLoad_CookieSecureFromYAMLBool(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("auth:\n  cookie_secure: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.Auth.CookieSecure {
		t.Error("cookie_secure: true in YAML should set CookieSecure")
	}
}

func TestLoad_RejectsBadCookieSecureAndBaseURL(t *testing.T) {
	for _, tc := range []struct{ env, value string }{
		{"CZ_AUTH_COOKIE_SECURE", "sometimes"},
		{"CZ_SERVER_BASE_URL", "git.example.com"},
		{"CZ_SERVER_BASE_URL", "ftp://git.example.com"},
		{"CZ_SERVER_BASE_URL", "https://"},
		{"CZ_SERVER_BASE_URL", "/relative"},
	} {
		t.Run(tc.env+"="+tc.value, func(t *testing.T) {
			t.Setenv(tc.env, tc.value)
			if _, err := config.Load(""); err == nil {
				t.Errorf("%s=%s: want a startup error", tc.env, tc.value)
			}
		})
	}
}

func TestLoad_AutoMigrateDefaultsOffAndEnv(t *testing.T) {
	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Database.AutoMigrate {
		t.Error("auto_migrate must default to off")
	}

	t.Setenv("CZ_DATABASE_AUTO_MIGRATE", "true")
	cfg, err = config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.Database.AutoMigrate {
		t.Error("CZ_DATABASE_AUTO_MIGRATE=true must turn auto_migrate on")
	}
}

func TestLoad_RetentionDefaultsAndEnv(t *testing.T) {
	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Retention.WebhookDeliveries != 30*24*time.Hour || cfg.Retention.ReadNotifications != 90*24*time.Hour {
		t.Errorf("defaults: want 720h and 2160h, got %+v", cfg.Retention)
	}

	t.Setenv("CZ_RETENTION_WEBHOOK_DELIVERIES", "0")
	t.Setenv("CZ_RETENTION_READ_NOTIFICATIONS", "48h")
	cfg, err = config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Retention.WebhookDeliveries != 0 || cfg.Retention.ReadNotifications != 48*time.Hour {
		t.Errorf("env: want 0 and 48h, got %+v", cfg.Retention)
	}
}

func TestLoad_RetentionRejectsNegative(t *testing.T) {
	t.Setenv("CZ_RETENTION_READ_NOTIFICATIONS", "-1h")
	if _, err := config.Load(""); err == nil {
		t.Error("want an error for a negative retention")
	}
}

func TestLoad_UsernameHold(t *testing.T) {
	cfg, err := config.Load("")
	if err != nil || cfg.Accounts.UsernameHold != 90*24*time.Hour {
		t.Fatalf("default %v, %v", cfg.Accounts.UsernameHold, err)
	}
	t.Setenv("CZ_ACCOUNTS_USERNAME_HOLD", "0")
	if cfg, err = config.Load(""); err != nil || cfg.Accounts.UsernameHold != 0 {
		t.Errorf("env: %v, %v", cfg.Accounts.UsernameHold, err)
	}
	t.Setenv("CZ_ACCOUNTS_USERNAME_HOLD", "-1h")
	if _, err := config.Load(""); err == nil {
		t.Error("want an error for a negative hold")
	}
}

func TestLoad_ImportPackageBytes(t *testing.T) {
	cfg, err := config.Load("")
	if err != nil || cfg.Import.MaxPackageBytes != 50<<30 {
		t.Fatalf("default %d, %v", cfg.Import.MaxPackageBytes, err)
	}
	t.Setenv("CZ_IMPORT_MAX_PACKAGE_BYTES", "0")
	if cfg, err = config.Load(""); err != nil || cfg.Import.MaxPackageBytes != 0 {
		t.Errorf("env: %d, %v", cfg.Import.MaxPackageBytes, err)
	}
	t.Setenv("CZ_IMPORT_MAX_PACKAGE_BYTES", "-1")
	if _, err := config.Load(""); err == nil {
		t.Error("want an error for a negative limit")
	}
}

func TestLoad_GitObjectBytes(t *testing.T) {
	cfg, err := config.Load("")
	if err != nil || cfg.Git.MaxObjectBytes != 100<<20 {
		t.Fatalf("default %d, %v", cfg.Git.MaxObjectBytes, err)
	}
	t.Setenv("CZ_GIT_MAX_OBJECT_BYTES", "0")
	if cfg, err = config.Load(""); err != nil || cfg.Git.MaxObjectBytes != 0 {
		t.Errorf("env: %d, %v", cfg.Git.MaxObjectBytes, err)
	}
	t.Setenv("CZ_GIT_MAX_OBJECT_BYTES", "-1")
	if _, err := config.Load(""); err == nil {
		t.Error("want an error for a negative limit")
	}
}

func TestLoad_AdvisoriesDefaultsAndEnv(t *testing.T) {
	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Advisories.StaleAfter != 720*time.Hour || !cfg.Advisories.ExternalLinks || cfg.Advisories.RegistryURLs["npm"] != "https://www.npmjs.com/package" ||
		cfg.Advisories.RegistryURLs["go"] != "https://pkg.go.dev" {
		t.Errorf("defaults: %+v", cfg.Advisories)
	}

	t.Setenv("CZ_ADVISORIES_EXTERNAL_LINKS", "false")
	t.Setenv("CZ_ADVISORIES_REGISTRY_URLS_NPM", "https://npm.corp.example/pkg")
	cfg, err = config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Advisories.ExternalLinks || cfg.Advisories.RegistryURLs["npm"] != "https://npm.corp.example/pkg" ||
		cfg.Advisories.RegistryURLs["cargo"] != "https://crates.io/crates" {
		t.Errorf("env: %+v", cfg.Advisories)
	}
}

func TestLoad_AdvisoriesRejectsABadRegistryURL(t *testing.T) {
	for _, value := range []string{"ftp://npm.example", "npm.example/pkg", "https://"} {
		t.Run(value, func(t *testing.T) {
			t.Setenv("CZ_ADVISORIES_REGISTRY_URLS_NPM", value)
			_, err := config.Load("")
			if err == nil || !strings.Contains(err.Error(), "advisories.registry_urls.npm") {
				t.Errorf("registry_urls.npm=%q: want an error naming the key, got %v", value, err)
			}
		})
	}
}

func TestLoad_AdvisoriesRejectsANonPositiveStaleAfter(t *testing.T) {
	t.Setenv("CZ_ADVISORIES_STALE_AFTER", "0s")
	if _, err := config.Load(""); err == nil || !strings.Contains(err.Error(), "advisories.stale_after") {
		t.Errorf("want an error naming advisories.stale_after, got %v", err)
	}
}

func TestOAuthConfig_GoogleNeedsTheIDAndTheSecret(t *testing.T) {
	for _, tc := range []struct {
		id, secret string
		want       bool
	}{{"", "", false}, {"id", "", false}, {"", "secret", false}, {"id", "secret", true}} {
		if got := (config.OAuthConfig{GoogleClientID: tc.id, GoogleClientSecret: tc.secret}).GoogleConfigured(); got != tc.want {
			t.Errorf("id %q, secret %q = %v, want %v", tc.id, tc.secret, got, tc.want)
		}
	}
}

func TestLoad_AllowedActionSources(t *testing.T) {
	cfg, err := config.Load("")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.CI.AllowsActionSource("github.com", "actions", "checkout") {
		t.Error("an outside source is allowed by default")
	}
	t.Setenv("CZ_CI_ALLOWED_ACTION_SOURCES", "github.com/acme/tools,git.example:8443/org/*,codeberg.org/*")
	if cfg, err = config.Load(""); err != nil {
		t.Fatal(err)
	}
	for src, want := range map[[3]string]bool{
		{"github.com", "acme", "tools"}: true, {"GitHub.com", "Acme", "Tools"}: true, {"github.com", "acme", "tools2"}: false,
		{"git.example:8443", "org", "x"}: true, {"git.example", "org", "x"}: false, {"git.example:8443", "org2", "x"}: false,
		{"codeberg.org", "a", "b"}: true, {"evil-codeberg.org", "a", "b"}: false,
	} {
		if got := cfg.CI.AllowsActionSource(src[0], src[1], src[2]); got != want {
			t.Errorf("%v: %t", src, got)
		}
	}
	for _, bad := range []string{"*", "github.com", "https://github.com/a/b", "github.com/a/b/c", "git*/a/b", "github.com/*/b", "github.com/a*"} {
		t.Setenv("CZ_CI_ALLOWED_ACTION_SOURCES", bad)
		if _, err := config.Load(""); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestSMTPConfig_Problem(t *testing.T) {
	tests := []struct {
		name string
		cfg  config.SMTPConfig
		want bool
	}{
		{"465 without TLS", config.SMTPConfig{Host: "smtp.test.invalid", Port: 465}, true},
		{"465 with TLS", config.SMTPConfig{Host: "smtp.test.invalid", Port: 465, TLS: true}, false},
		{"587 without TLS", config.SMTPConfig{Host: "smtp.test.invalid", Port: 587}, false},
		{"587 with TLS", config.SMTPConfig{Host: "smtp.test.invalid", Port: 587, TLS: true}, false},
		{"email off", config.SMTPConfig{Port: 465}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.cfg.Problem(); (got != "") != tt.want {
				t.Errorf("Problem() = %q, want a problem: %v", got, tt.want)
			}
		})
	}
}
