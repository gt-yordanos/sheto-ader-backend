package verify

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Verification struct {
	ID                 uuid.UUID
	BusinessID         uuid.UUID
	UserID             uuid.UUID
	DeviceID           uuid.NullUUID
	ClientID           uuid.UUID
	Context            string
	Source             string
	Provider           sql.NullString
	Variant            sql.NullString
	InputFP            []byte
	CanonicalRef       sql.NullString
	Outcome            string
	PrimaryReason      sql.NullString
	ReceiverMatch      sql.NullString
	Checks             []byte
	AmountSantim       sql.NullInt64
	PayerName          sql.NullString
	PayerAcctMasked    sql.NullString
	ReceiverName       sql.NullString
	ReceiverAcctMasked sql.NullString
	ReceiptTime        sql.NullTime
	TimePrecision      sql.NullString
	ConfigVersion      sql.NullInt64
	RawMin             []byte
	OverrideKind       sql.NullString
	OverrideBy         uuid.NullUUID
	OverrideReason     sql.NullString
	OverrideAt         sql.NullTime
	RequestHash        []byte
	Currency           sql.NullString
	FeeSantim          sql.NullInt64
	TotalPaidSantim    sql.NullInt64
	TransactionType    sql.NullString
	ImageHash          []byte
	CreatedAt          time.Time
}

type scanner interface {
	Scan(dest ...any) error
}

const verificationColumns = "id,business_id,user_id,device_id,client_id,context,source,provider,variant,input_fp,canonical_ref,outcome,primary_reason,receiver_match,checks,amount_santim,payer_name,payer_acct_masked,receiver_name,receiver_acct_masked,receipt_time,time_precision,config_version,raw_min,override_kind,override_by,override_reason,override_at,request_hash,currency,fee_santim,total_paid_santim,transaction_type,image_hash,created_at"

func prefixedColumns(prefix string) string {
	parts := strings.Split(verificationColumns, ",")
	for i, part := range parts {
		parts[i] = prefix + "." + part
	}
	return strings.Join(parts, ",")
}

func scanVerification(row scanner) (Verification, error) {
	var v Verification
	err := row.Scan(
		&v.ID, &v.BusinessID, &v.UserID, &v.DeviceID, &v.ClientID,
		&v.Context, &v.Source, &v.Provider, &v.Variant, &v.InputFP,
		&v.CanonicalRef, &v.Outcome, &v.PrimaryReason, &v.ReceiverMatch,
		&v.Checks, &v.AmountSantim, &v.PayerName, &v.PayerAcctMasked,
		&v.ReceiverName, &v.ReceiverAcctMasked, &v.ReceiptTime, &v.TimePrecision,
		&v.ConfigVersion, &v.RawMin, &v.OverrideKind, &v.OverrideBy,
		&v.OverrideReason, &v.OverrideAt, &v.RequestHash, &v.Currency,
		&v.FeeSantim, &v.TotalPaidSantim, &v.TransactionType, &v.ImageHash,
		&v.CreatedAt,
	)
	return v, err
}

type Store struct {
	pool *pgxpool.Pool
}

func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

func (s *Store) FindByClient(ctx context.Context, businessID uuid.UUID, clientID uuid.UUID) (Verification, bool, error) {
	row := s.pool.QueryRow(ctx, "SELECT "+verificationColumns+" FROM verifications WHERE business_id=$1 AND client_id=$2", businessID, clientID)
	return findOne(row)
}

func (s *Store) FindByID(ctx context.Context, businessID uuid.UUID, id uuid.UUID) (Verification, bool, error) {
	row := s.pool.QueryRow(ctx, "SELECT "+verificationColumns+" FROM verifications WHERE business_id=$1 AND id=$2", businessID, id)
	return findOne(row)
}

func findOne(row scanner) (Verification, bool, error) {
	verification, err := scanVerification(row)
	if isNoRows(err) {
		return Verification{}, false, nil
	}
	if err != nil {
		return Verification{}, false, err
	}
	return verification, true, nil
}

func (s *Store) Insert(ctx context.Context, v Verification) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO verifications (
			id, business_id, user_id, device_id, client_id, context, source,
			provider, variant, input_fp, canonical_ref, outcome, primary_reason,
			receiver_match, checks, amount_santim, payer_name, payer_acct_masked,
			receiver_name, receiver_acct_masked, receipt_time, time_precision,
			config_version, raw_min, request_hash, currency, fee_santim,
			total_paid_santim, transaction_type, image_hash
		) VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,
			$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30
		)
		ON CONFLICT (business_id, client_id) DO NOTHING`,
		v.ID, v.BusinessID, v.UserID, nullableUUID(v.DeviceID), v.ClientID, v.Context, v.Source,
		v.Provider, v.Variant, v.InputFP, v.CanonicalRef, v.Outcome, v.PrimaryReason,
		v.ReceiverMatch, v.Checks, v.AmountSantim, v.PayerName, v.PayerAcctMasked,
		v.ReceiverName, v.ReceiverAcctMasked, v.ReceiptTime, v.TimePrecision,
		v.ConfigVersion, v.RawMin, v.RequestHash, v.Currency, v.FeeSantim,
		v.TotalPaidSantim, v.TransactionType, v.ImageHash)
	return err
}

func (s *Store) UpdateResult(ctx context.Context, v Verification) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE verifications SET
			provider=$2, variant=$3, input_fp=$4, canonical_ref=$5, outcome=$6,
			primary_reason=$7, receiver_match=$8, checks=$9, amount_santim=$10,
			payer_name=$11, payer_acct_masked=$12, receiver_name=$13,
			receiver_acct_masked=$14, receipt_time=$15, time_precision=$16,
			config_version=$17, raw_min=$18, currency=$19, fee_santim=$20,
			total_paid_santim=$21, transaction_type=$22
		WHERE id=$1`,
		v.ID, v.Provider, v.Variant, v.InputFP, v.CanonicalRef, v.Outcome,
		v.PrimaryReason, v.ReceiverMatch, v.Checks, v.AmountSantim, v.PayerName,
		v.PayerAcctMasked, v.ReceiverName, v.ReceiverAcctMasked, v.ReceiptTime,
		v.TimePrecision, v.ConfigVersion, v.RawMin, v.Currency, v.FeeSantim,
		v.TotalPaidSantim, v.TransactionType)
	return err
}

func (s *Store) UpdateOverride(ctx context.Context, id uuid.UUID, kind string, reason string, by uuid.UUID, at time.Time) (Verification, error) {
	row := s.pool.QueryRow(ctx, `
		UPDATE verifications SET outcome='verified', primary_reason=NULL,
			override_kind=$2, override_by=$3, override_reason=$4, override_at=$5
		WHERE id=$1 AND outcome IN ('receiver_weak','stale')
		RETURNING `+verificationColumns, id, kind, by, reason, at)
	return scanVerification(row)
}

func (s *Store) BusinessSettings(ctx context.Context, businessID uuid.UUID) (BusinessSettings, error) {
	settings := BusinessSettings{FreshnessMinutes: 120, RepaymentWindowHours: 48, ScanAlertThreshold: 5, UnverifiedPolicy: "manager"}
	err := s.pool.QueryRow(ctx, `
		SELECT freshness_minutes, repayment_window_hours, scan_alert_threshold, unverified_policy
		FROM business_settings WHERE business_id=$1`, businessID).
		Scan(&settings.FreshnessMinutes, &settings.RepaymentWindowHours, &settings.ScanAlertThreshold, &settings.UnverifiedPolicy)
	if isNoRows(err) {
		return settings, nil
	}
	return settings, err
}

func (s *Store) SavedAccounts(ctx context.Context, businessID uuid.UUID, provider string) ([]SavedAccount, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT kind, COALESCE(holder_name,''), COALESCE(acct_last4,''), COALESCE(phone,'')
		FROM money_accounts
		WHERE business_id=$1 AND active AND kind IN ('bank','wallet')
		  AND (provider_code IS NULL OR provider_code=$2)`, businessID, provider)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	accounts := []SavedAccount{}
	for rows.Next() {
		var account SavedAccount
		if err := rows.Scan(&account.Kind, &account.HolderName, &account.AcctLast4, &account.Phone); err != nil {
			return nil, err
		}
		account.Provider = provider
		accounts = append(accounts, account)
	}
	return accounts, rows.Err()
}

func (s *Store) CountRejections(ctx context.Context, businessID uuid.UUID, userID uuid.UUID, since time.Time) (int, error) {
	var count int
	err := s.pool.QueryRow(ctx, `
		SELECT count(*)::int FROM verifications
		WHERE business_id=$1 AND user_id=$2 AND created_at >= $3
		  AND outcome IN ('receiver_mismatch','duplicate','stale')`, businessID, userID, since).Scan(&count)
	return count, err
}

func (s *Store) InsertSecurityEvent(ctx context.Context, event SecurityEvent) error {
	detail, err := json.Marshal(event.Detail)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO security_events (id, business_id, user_id, device_id, kind, detail)
		VALUES ($1,$2,$3,$4,$5,$6)`,
		event.ID, event.BusinessID, event.UserID, nullableUUID(event.DeviceID), event.Kind, detail)
	return err
}

func (s *Store) CheckClaim(ctx context.Context, provider string, ref string, businessID uuid.UUID) (ClaimOwner, error) {
	return CheckClaim(ctx, s.pool, provider, ref, businessID)
}

func (s *Store) ReverifyCandidates(ctx context.Context, limit int) ([]Verification, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+prefixedColumns("v")+`
		FROM verifications v
		LEFT JOIN provider_variants pv ON pv.variant_code = v.variant
		LEFT JOIN provider_variant_versions published
		  ON published.variant_code = pv.variant_code AND published.state = 'published'
		WHERE v.outcome = 'pending'
		   OR (v.outcome = 'verified' AND (v.input_fp IS NULL OR v.config_version IS NULL
		       OR (published.version IS NOT NULL AND v.config_version < published.version)))
		ORDER BY v.created_at ASC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Verification{}
	for rows.Next() {
		verification, err := scanVerification(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, verification)
	}
	return items, rows.Err()
}

func (s *Store) InsertProviderHealth(ctx context.Context, variant string, ok bool, latency int, errorCode string) error {
	var code any
	if errorCode != "" {
		code = errorCode
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO provider_health (variant_code, checked_at, shape_ok, latency_ms, error)
		VALUES ($1, now(), $2, $3, $4)`, variant, ok, latency, code)
	return err
}

func (s *Store) PurgeRaw(ctx context.Context, cutoff time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE verifications SET raw_min=NULL
		WHERE raw_min IS NOT NULL AND created_at < $1`, cutoff)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func nullableUUID(value uuid.NullUUID) any {
	if !value.Valid {
		return nil
	}
	return value.UUID
}

func isNoRows(err error) bool {
	return errors.Is(err, pgx.ErrNoRows) || errors.Is(err, sql.ErrNoRows)
}
