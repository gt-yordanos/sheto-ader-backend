package config

import (
	"testing"
	"time"
)

func TestLoadRequiresCoreEnvironment(t *testing.T) {
	required := []string{
		"DATABASE_URL",
		"JWT_PRIVATE_KEY",
		"JWT_PUBLIC_KEY",
		"DATA_ENCRYPTION_KEY",
		"SMS_PROVIDER",
	}
	for _, name := range required {
		t.Setenv(name, "")
	}

	if _, err := Load(); err == nil {
		t.Fatal("expected missing environment error")
	}
}

func TestLoadDefaults(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:pass@localhost:5432/db?sslmode=disable")
	t.Setenv("JWT_PRIVATE_KEY", "/tmp/private.pem")
	t.Setenv("JWT_PUBLIC_KEY", "/tmp/public.pem")
	t.Setenv("DATA_ENCRYPTION_KEY", "/tmp/key.b64")
	t.Setenv("SMS_PROVIDER", "log")
	t.Setenv("HTTP_PORT", "")
	t.Setenv("METRICS_PORT", "")
	t.Setenv("DB_MAX_CONNS", "")
	t.Setenv("DB_MIN_CONNS", "")
	t.Setenv("RATE_LIMIT_REQUESTS", "")
	t.Setenv("RATE_LIMIT_WINDOW_SECONDS", "")
	t.Setenv("VERIFY_RATE_REQUESTS", "")
	t.Setenv("VERIFY_RATE_WINDOW_SECONDS", "")
	t.Setenv("VERIFY_SYNC_BUDGET_SECONDS", "")
	t.Setenv("RAW_MIN_RETENTION_DAYS", "")
	t.Setenv("LATE_ENTRY_MAX_DAYS", "")
	t.Setenv("ROLLUP_RECONCILE_SECONDS", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.HTTPPort != 8080 {
		t.Fatalf("HTTPPort = %d, want 8080", cfg.HTTPPort)
	}
	if cfg.MetricsPort != 9090 {
		t.Fatalf("MetricsPort = %d, want 9090", cfg.MetricsPort)
	}
	if cfg.TrialDays != 14 {
		t.Fatalf("TrialDays = %d, want 14", cfg.TrialDays)
	}
	if cfg.AccessTokenTTLSeconds != 900 {
		t.Fatalf("AccessTokenTTLSeconds = %d, want 900", cfg.AccessTokenTTLSeconds)
	}
	if cfg.RefreshTokenTTLSeconds != 2592000 {
		t.Fatalf("RefreshTokenTTLSeconds = %d, want 2592000", cfg.RefreshTokenTTLSeconds)
	}
	if cfg.RefreshReuseGraceSeconds != 30 {
		t.Fatalf("RefreshReuseGraceSeconds = %d, want 30", cfg.RefreshReuseGraceSeconds)
	}
	if cfg.RateLimitRequests != 120 {
		t.Fatalf("RateLimitRequests = %d, want 120", cfg.RateLimitRequests)
	}
	if cfg.RateLimitWindow != 60*time.Second {
		t.Fatalf("RateLimitWindow = %s, want 60s", cfg.RateLimitWindow)
	}
	if cfg.VerifyRateRequests != 30 {
		t.Fatalf("VerifyRateRequests = %d, want 30", cfg.VerifyRateRequests)
	}
	if cfg.VerifySyncBudget != 8*time.Second {
		t.Fatalf("VerifySyncBudget = %s, want 8s", cfg.VerifySyncBudget)
	}
	if cfg.RawMinRetentionDays != 90 {
		t.Fatalf("RawMinRetentionDays = %d, want 90", cfg.RawMinRetentionDays)
	}
}

func TestLoadRejectsInvalidInteger(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:pass@localhost:5432/db?sslmode=disable")
	t.Setenv("JWT_PRIVATE_KEY", "/tmp/private.pem")
	t.Setenv("JWT_PUBLIC_KEY", "/tmp/public.pem")
	t.Setenv("DATA_ENCRYPTION_KEY", "/tmp/key.b64")
	t.Setenv("SMS_PROVIDER", "log")
	t.Setenv("HTTP_PORT", "not-a-number")

	if _, err := Load(); err == nil {
		t.Fatal("expected invalid integer error")
	}
}
