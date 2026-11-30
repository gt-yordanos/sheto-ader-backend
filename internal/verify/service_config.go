package verify

import (
	"time"

	"github.com/shetoader/backend/internal/platform/config"
)

type Config struct {
	RateRequests        int
	RateWindow          time.Duration
	SyncBudget          time.Duration
	RawMinRetentionDays int
	ETProxyURL          string
	DataEncryptionKey   string
	ConfigChannel       string
	PollInterval        time.Duration
	MaxBodyBytes        int64
	PDFMaxBodyBytes     int64
}

func ConfigFromPlatform(base config.Config) Config {
	return Config{
		RateRequests:        base.VerifyRateRequests,
		RateWindow:          base.VerifyRateWindow,
		SyncBudget:          base.VerifySyncBudget,
		RawMinRetentionDays: base.RawMinRetentionDays,
		ETProxyURL:          base.ETProxyURL,
		DataEncryptionKey:   base.DataEncryptionKey,
	}
}
