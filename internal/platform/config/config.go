package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	AppEnv                   string
	AppVersion               string
	DatabaseURL              string
	JWTPublicKey             string
	JWTPrivateKey            string
	DataEncryptionKey        string
	SMSProvider              string
	PushProvider             string
	ObjectStore              string
	ObjectStoreDir           string
	ETProxyURL               string
	SentryDSN                string
	TrialDays                int
	AccessTokenTTLSeconds    int
	RefreshTokenTTLSeconds   int
	RefreshReuseGraceSeconds int
	RateLimitRequests        int
	RateLimitWindow          time.Duration
	VerifyRateRequests       int
	VerifyRateWindow         time.Duration
	VerifySyncBudget         time.Duration
	RawMinRetentionDays      int
	LateEntryMaxDays         int
	RollupReconcileSeconds   int
	HTTPPort                 int
	MetricsPort              int
	LogLevel                 string
	MigrationsDir            string
	DBMaxConns               int32
	DBMinConns               int32
	DBMaxConnLifetime        time.Duration
	DBMaxConnIdleTime        time.Duration
	ReadTimeout              time.Duration
	WriteTimeout             time.Duration
	IdleTimeout              time.Duration
	ShutdownTimeout          time.Duration
}

func Load() (Config, error) {
	required := []string{
		"DATABASE_URL",
		"JWT_PRIVATE_KEY",
		"JWT_PUBLIC_KEY",
		"DATA_ENCRYPTION_KEY",
		"SMS_PROVIDER",
	}

	missing := make([]string, 0, len(required))
	for _, name := range required {
		if strings.TrimSpace(os.Getenv(name)) == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return Config{}, fmt.Errorf("missing required environment variables: %s", strings.Join(missing, ", "))
	}

	cfg := Config{
		AppEnv:            envString("APP_ENV", "dev"),
		AppVersion:        envString("APP_VERSION", "dev"),
		DatabaseURL:       os.Getenv("DATABASE_URL"),
		JWTPublicKey:      os.Getenv("JWT_PUBLIC_KEY"),
		JWTPrivateKey:     os.Getenv("JWT_PRIVATE_KEY"),
		DataEncryptionKey: os.Getenv("DATA_ENCRYPTION_KEY"),
		SMSProvider:       os.Getenv("SMS_PROVIDER"),
		PushProvider:      envString("PUSH_PROVIDER", "log"),
		ObjectStore:       envString("OBJECT_STORE", "local"),
		ObjectStoreDir:    envString("OBJECT_STORE_DIR", "var/objects"),
		ETProxyURL:        os.Getenv("ET_PROXY_URL"),
		SentryDSN:         os.Getenv("SENTRY_DSN"),
		LogLevel:          envString("LOG_LEVEL", "info"),
		MigrationsDir:     envString("MIGRATIONS_DIR", "db/migrations"),
	}

	var err error
	if cfg.TrialDays, err = envInt("TRIAL_DAYS", 14); err != nil {
		return Config{}, err
	}
	if cfg.AccessTokenTTLSeconds, err = envInt("ACCESS_TOKEN_TTL_SECONDS", 900); err != nil {
		return Config{}, err
	}
	if cfg.RefreshTokenTTLSeconds, err = envInt("REFRESH_TOKEN_TTL_SECONDS", 2592000); err != nil {
		return Config{}, err
	}
	if cfg.RefreshReuseGraceSeconds, err = envInt("REFRESH_REUSE_GRACE_SECONDS", 30); err != nil {
		return Config{}, err
	}
	if cfg.RateLimitRequests, err = envInt("RATE_LIMIT_REQUESTS", 120); err != nil {
		return Config{}, err
	}
	if cfg.RateLimitWindow, err = envDurationSeconds("RATE_LIMIT_WINDOW_SECONDS", 60); err != nil {
		return Config{}, err
	}
	if cfg.VerifyRateRequests, err = envInt("VERIFY_RATE_REQUESTS", 30); err != nil {
		return Config{}, err
	}
	if cfg.VerifyRateWindow, err = envDurationSeconds("VERIFY_RATE_WINDOW_SECONDS", 60); err != nil {
		return Config{}, err
	}
	if cfg.VerifySyncBudget, err = envDurationSeconds("VERIFY_SYNC_BUDGET_SECONDS", 8); err != nil {
		return Config{}, err
	}
	if cfg.RawMinRetentionDays, err = envInt("RAW_MIN_RETENTION_DAYS", 90); err != nil {
		return Config{}, err
	}
	if cfg.LateEntryMaxDays, err = envInt("LATE_ENTRY_MAX_DAYS", 7); err != nil {
		return Config{}, err
	}
	if cfg.RollupReconcileSeconds, err = envInt("ROLLUP_RECONCILE_SECONDS", 3600); err != nil {
		return Config{}, err
	}
	if cfg.HTTPPort, err = envInt("HTTP_PORT", 8080); err != nil {
		return Config{}, err
	}
	if cfg.MetricsPort, err = envInt("METRICS_PORT", 9090); err != nil {
		return Config{}, err
	}
	maxConns, err := envInt("DB_MAX_CONNS", 10)
	if err != nil {
		return Config{}, err
	}
	minConns, err := envInt("DB_MIN_CONNS", 2)
	if err != nil {
		return Config{}, err
	}
	cfg.DBMaxConns = int32(maxConns)
	cfg.DBMinConns = int32(minConns)
	if cfg.DBMaxConnLifetime, err = envDurationSeconds("DB_MAX_CONN_LIFETIME_SECONDS", 3600); err != nil {
		return Config{}, err
	}
	if cfg.DBMaxConnIdleTime, err = envDurationSeconds("DB_MAX_CONN_IDLE_SECONDS", 300); err != nil {
		return Config{}, err
	}
	if cfg.ReadTimeout, err = envDurationSeconds("HTTP_READ_TIMEOUT_SECONDS", 10); err != nil {
		return Config{}, err
	}
	if cfg.WriteTimeout, err = envDurationSeconds("HTTP_WRITE_TIMEOUT_SECONDS", 15); err != nil {
		return Config{}, err
	}
	if cfg.IdleTimeout, err = envDurationSeconds("HTTP_IDLE_TIMEOUT_SECONDS", 60); err != nil {
		return Config{}, err
	}
	if cfg.ShutdownTimeout, err = envDurationSeconds("SHUTDOWN_TIMEOUT_SECONDS", 20); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

func envString(name string, fallback string) string {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback
	}
	return value
}

func envInt(name string, fallback int) (int, error) {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("invalid integer for %s: %q", name, value)
	}
	return parsed, nil
}

func envDurationSeconds(name string, fallback int) (time.Duration, error) {
	seconds, err := envInt(name, fallback)
	if err != nil {
		return 0, err
	}
	return time.Duration(seconds) * time.Second, nil
}
