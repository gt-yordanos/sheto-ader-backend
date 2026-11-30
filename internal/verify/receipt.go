package verify

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Receipt struct {
	Provider           string
	Variant            string
	Version            int
	CanonicalRef       string
	AmountSantim       int64
	Currency           string
	PayerName          string
	PayerAcctMasked    string
	ReceiverName       string
	ReceiverAcctMasked string
	ReceiptTime        time.Time
	TimePrecision      string
	Reason             string
	TransactionType    string
	FeeSantim          int64
	TotalPaidSantim    int64
	NotFound           bool
	NotFoundConfidence string
	NeedsInput         []string
}

func (r Receipt) Redacted() map[string]any {
	return map[string]any{
		"provider":             safeText(r.Provider, 64),
		"variant":              safeText(r.Variant, 64),
		"config_version":       r.Version,
		"canonical_ref":        safeText(r.CanonicalRef, 128),
		"amount_santim":        r.AmountSantim,
		"currency":             safeText(r.Currency, 8),
		"payer_name":           safeText(r.PayerName, 128),
		"payer_acct_masked":    safeText(r.PayerAcctMasked, 64),
		"receiver_name":        safeText(r.ReceiverName, 128),
		"receiver_acct_masked": safeText(r.ReceiverAcctMasked, 64),
		"receipt_time":         formatTime(r.ReceiptTime),
		"time_precision":       r.TimePrecision,
		"transaction_type":     safeText(r.TransactionType, 64),
		"fee_santim":           r.FeeSantim,
		"total_paid_santim":    r.TotalPaidSantim,
	}
}

func safeText(value string, max int) string {
	value = strings.TrimSpace(value)
	if len(value) > max {
		value = value[:max]
	}
	return value
}

func formatTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

func parseAmount(value any) (int64, bool) {
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "" || text == "<nil>" {
		return 0, false
	}
	text = amountCleanPattern.ReplaceAllString(text, "")
	if text == "" {
		return 0, false
	}
	negative := strings.HasPrefix(text, "-")
	text = strings.TrimPrefix(text, "-")
	if strings.Count(text, ".") == 1 {
		parts := strings.SplitN(text, ".", 2)
		if len(parts[1]) > 2 {
			return 0, false
		}
		for len(parts[1]) < 2 {
			parts[1] += "0"
		}
		text = parts[0] + parts[1]
	} else if strings.Contains(text, ".") {
		return 0, false
	}
	if !digitsPattern.MatchString(text) {
		return 0, false
	}
	amount, err := strconv.ParseInt(text, 10, 64)
	if err != nil || amount < 0 {
		return 0, false
	}
	if negative {
		amount = -amount
	}
	return amount, true
}

func parseReceiptTime(value any, cfg VariantConfig) (time.Time, string, bool) {
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "" || text == "<nil>" {
		return time.Time{}, "", false
	}
	loc := time.UTC
	if cfg.Time.Zone != "" {
		if loaded, err := time.LoadLocation(cfg.Time.Zone); err == nil {
			loc = loaded
		}
	}
	if epoch, ok := value.(float64); ok && epoch > 1e9 {
		seconds := epoch
		if epoch > 1e12 {
			seconds = epoch / 1000
		}
		return time.Unix(int64(seconds), 0).UTC(), "datetime", true
	}
	for _, layout := range []string{
		time.RFC3339Nano, time.RFC3339,
		"2006-01-02 15:04:05", "2006-01-02T15:04:05",
		"02/01/2006 15:04:05", "02/01/2006 15:04",
	} {
		if parsed, err := time.ParseInLocation(layout, text, loc); err == nil {
			return parsed.UTC(), "datetime", true
		}
	}
	for _, layout := range []string{"2006-01-02", "02/01/2006"} {
		if parsed, err := time.ParseInLocation(layout, text, loc); err == nil {
			return parsed.UTC(), "date", true
		}
	}
	return time.Time{}, "", false
}

func maskAccount(raw string, rule string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || rule == "none" {
		return ""
	}
	if strings.ContainsAny(raw, "*•") {
		return safeText(raw, 64)
	}
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, raw)
	if len(digits) < 4 {
		return ""
	}
	first, last := 0, 4
	if match := keepPattern.FindStringSubmatch(rule); len(match) == 3 {
		first, _ = strconv.Atoi(match[1])
		last, _ = strconv.Atoi(match[2])
	} else if match := lastPattern.FindStringSubmatch(rule); len(match) == 2 {
		last, _ = strconv.Atoi(match[1])
	}
	if first+last >= len(digits) {
		first = 0
	}
	if last > len(digits) {
		last = len(digits)
	}
	masked := strings.Repeat("*", len(digits)-first-last)
	return safeText(digits[:first]+masked+digits[len(digits)-last:], 64)
}

var (
	amountCleanPattern = regexp.MustCompile(`(?i)[\s,ETBirrNFBr\s]`)
	digitsPattern      = regexp.MustCompile(`^[0-9]+$`)
)
