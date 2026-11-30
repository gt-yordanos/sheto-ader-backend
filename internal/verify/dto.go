package verify

import (
	"database/sql"
	"time"

	"github.com/google/uuid"
)

type CreateVerificationRequest struct {
	ClientID             uuid.UUID         `json:"client_id"`
	Context              string            `json:"context"`
	Source               string            `json:"source"`
	Text                 string            `json:"text"`
	Hint                 string            `json:"hint"`
	Extra                map[string]string `json:"extra"`
	ImageHash            string            `json:"image_hash"`
	ExpectedAmountSantim int64             `json:"expected_amount_santim"`
	Currency             string            `json:"currency"`
}

type OverrideRequest struct {
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
}

type VerificationResponse struct {
	ID                 string         `json:"id"`
	ClientID           string         `json:"client_id"`
	Context            string         `json:"context"`
	Source             string         `json:"source"`
	Provider           string         `json:"provider,omitempty"`
	Variant            string         `json:"variant,omitempty"`
	Outcome            string         `json:"outcome"`
	PrimaryReason      string         `json:"primary_reason,omitempty"`
	ReceiverMatch      string         `json:"receiver_match,omitempty"`
	Checks             map[string]any `json:"checks"`
	AmountSantim       int64          `json:"amount_santim,omitempty"`
	Currency           string         `json:"currency,omitempty"`
	PayerName          string         `json:"payer_name,omitempty"`
	PayerAcctMasked    string         `json:"payer_acct_masked,omitempty"`
	ReceiverName       string         `json:"receiver_name,omitempty"`
	ReceiverAcctMasked string         `json:"receiver_acct_masked,omitempty"`
	ReceiptTime        string         `json:"receipt_time,omitempty"`
	TimePrecision      string         `json:"time_precision,omitempty"`
	ConfigVersion      int64          `json:"config_version,omitempty"`
	RawMin             map[string]any `json:"raw_min,omitempty"`
	NeedsInput         []string       `json:"needs_input,omitempty"`
	Message            string         `json:"message,omitempty"`
	OverrideKind       string         `json:"override_kind,omitempty"`
	OverrideAt         string         `json:"override_at,omitempty"`
	CreatedAt          string         `json:"created_at"`
	HTTPStatus         int            `json:"-"`
}

type BusinessSettings struct {
	FreshnessMinutes     int
	RepaymentWindowHours int
	ScanAlertThreshold   int
	UnverifiedPolicy     string
}

type SecurityEvent struct {
	ID         uuid.UUID
	BusinessID uuid.UUID
	UserID     uuid.UUID
	DeviceID   uuid.NullUUID
	Kind       string
	Detail     map[string]any
}

func nullText(value sql.NullString) string {
	if !value.Valid {
		return ""
	}
	return value.String
}

func nullInt(value sql.NullInt64) int64 {
	if !value.Valid {
		return 0
	}
	return value.Int64
}

func nullTime(value sql.NullTime) string {
	if !value.Valid {
		return ""
	}
	return value.Time.UTC().Format(time.RFC3339)
}
