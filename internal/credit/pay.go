package credit

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/shetoader/backend/internal/identity"
	"github.com/shetoader/backend/internal/money"
	"github.com/shetoader/backend/internal/platform/apierror"
	"github.com/shetoader/backend/internal/verify"
)

type receiptVerification struct {
	Context      string
	Outcome      string
	CanonicalRef string
	Provider     string
	Amount       sql.NullInt64
	TotalPaid    sql.NullInt64
}

func (s *Service) Pay(ctx context.Context, principal identity.Principal, creditID uuid.UUID, req PayRequest) (CreditEntry, error) {
	if req.AmountSantim <= 0 {
		return CreditEntry{}, apierror.Validation("Payment amount must be positive", nil)
	}
	if req.Method != money.BucketCash && req.Method != money.BucketBank {
		return CreditEntry{}, apierror.Validation("Invalid payment method", map[string]any{"method": req.Method})
	}
	if req.MoneyAccountID == nil || *req.MoneyAccountID == uuid.Nil {
		return CreditEntry{}, apierror.Validation("money_account_id is required", nil)
	}
	occurredAt := time.Now().UTC()
	if req.OccurredAt != nil {
		occurredAt = req.OccurredAt.UTC()
	}
	entryID, err := newEntryID(req.ID)
	if err != nil {
		return CreditEntry{}, err
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return CreditEntry{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var verification *receiptVerification
	if req.VerificationID != nil && *req.VerificationID != uuid.Nil {
		verification, err = loadReceipt(ctx, tx, principal.BusinessID, *req.VerificationID, req.AmountSantim)
		if err != nil {
			return CreditEntry{}, err
		}
	}

	var balance int64
	err = tx.QueryRow(ctx, `
		SELECT balance_santim
		FROM credits WHERE id=$1 AND business_id=$2
		FOR UPDATE
	`, creditID, principal.BusinessID).Scan(&balance)
	if errors.Is(err, pgx.ErrNoRows) {
		return CreditEntry{}, apierror.NotFound("Credit not found")
	}
	if err != nil {
		return CreditEntry{}, err
	}
	balanceAfter := balance - req.AmountSantim
	if balanceAfter < 0 {
		return CreditEntry{}, apierror.Validation("Payment exceeds remaining balance", map[string]any{"balance_santim": balance})
	}

	var accountKind string
	err = tx.QueryRow(ctx, `
		SELECT kind FROM money_accounts WHERE id=$1 AND business_id=$2 AND active=true
	`, *req.MoneyAccountID, principal.BusinessID).Scan(&accountKind)
	if errors.Is(err, pgx.ErrNoRows) {
		return CreditEntry{}, apierror.Validation("Invalid money_account_id", map[string]any{"money_account_id": req.MoneyAccountID})
	}
	if err != nil {
		return CreditEntry{}, err
	}
	bucket := money.BucketForKind(accountKind)
	if bucket != money.BucketCash && bucket != money.BucketBank {
		return CreditEntry{}, apierror.Validation("Credit payments require a cash or bank account", map[string]any{"money_account_id": req.MoneyAccountID})
	}
	if accountKind != req.Method {
		return CreditEntry{}, apierror.Validation("Invalid money account for payment method", map[string]any{"money_account_id": req.MoneyAccountID, "method": req.Method})
	}

	if verification != nil {
		claim, err := verify.Claim(ctx, tx, verification.Provider, verification.CanonicalRef, principal.BusinessID, "credit_payment", entryID)
		if err != nil {
			return CreditEntry{}, err
		}
		if !claim.Won {
			return CreditEntry{}, apierror.New(http.StatusConflict, "DUPLICATE_RECEIPT", "Receipt has already been claimed", nil, nil)
		}
	}

	var verificationID any
	if verification != nil {
		verificationID = *req.VerificationID
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO credit_entries (
			id, credit_id, business_id, kind, amount_santim, balance_after_santim,
			method, money_account_id, verification_id, by_user, occurred_at
		) VALUES ($1,$2,$3,'payment',$4,$5,$6,$7,$8,$9,$10)
	`, entryID, creditID, principal.BusinessID, req.AmountSantim, balanceAfter,
		req.Method, *req.MoneyAccountID, verificationID, principal.UserID, occurredAt)
	if err != nil {
		if isUniqueViolation(err) {
			return CreditEntry{}, apierror.New(http.StatusConflict, "IDEMPOTENCY_MISMATCH", "Credit entry ID was already used", nil, nil)
		}
		return CreditEntry{}, err
	}

	newStatus := "partial"
	if balanceAfter == 0 {
		newStatus = "paid"
	}
	tag, err := tx.Exec(ctx, `
		UPDATE credits SET balance_santim=$3, status=$4
		WHERE id=$1 AND business_id=$2 AND balance_santim=$5
	`, creditID, principal.BusinessID, balanceAfter, newStatus, balance)
	if err != nil {
		return CreditEntry{}, err
	}
	if tag.RowsAffected() != 1 {
		return CreditEntry{}, apierror.Validation("Payment exceeds remaining balance", map[string]any{"balance_santim": balance})
	}

	ms := money.NewService(nil).WithTx(tx)
	businessDate, err := ms.BusinessDate(ctx, principal.BusinessID, occurredAt)
	if err != nil {
		return CreditEntry{}, err
	}
	inserted, err := ms.AppendMovement(ctx, money.Movement{
		BusinessID:   principal.BusinessID,
		AccountID:    *req.MoneyAccountID,
		Direction:    "in",
		AmountSantim: req.AmountSantim,
		SourceType:   money.SourceCreditPayment,
		SourceID:     entryID,
		BusinessDate: businessDate,
		OccurredAt:   occurredAt,
	})
	if err != nil {
		return CreditEntry{}, err
	}
	if inserted {
		if err := ms.IncrementDailySummary(ctx, principal.BusinessID, businessDate, bucket, money.SourceCreditPayment, "in", req.AmountSantim); err != nil {
			return CreditEntry{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return CreditEntry{}, err
	}
	return loadEntry(ctx, s.db, principal.BusinessID, entryID)
}

func loadReceipt(ctx context.Context, db dbtx, businessID, verificationID uuid.UUID, amountSantim int64) (*receiptVerification, error) {
	var v receiptVerification
	var contextValue sql.NullString
	var outcome sql.NullString
	var canonicalRef sql.NullString
	var provider sql.NullString
	err := db.QueryRow(ctx, `
		SELECT context, outcome, canonical_ref, provider, amount_santim, total_paid_santim
		FROM verifications WHERE id=$1 AND business_id=$2
	`, verificationID, businessID).Scan(&contextValue, &outcome, &canonicalRef, &provider, &v.Amount, &v.TotalPaid)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apierror.Validation("Invalid verification_id", map[string]any{"verification_id": verificationID})
	}
	if err != nil {
		return nil, err
	}
	v.Context = contextValue.String
	v.Outcome = outcome.String
	v.CanonicalRef = strings.TrimSpace(canonicalRef.String)
	v.Provider = strings.TrimSpace(provider.String)

	if v.Context != "credit_payment" {
		return nil, apierror.Validation("Verification context must be credit_payment", nil)
	}
	if v.Outcome != "verified" {
		return nil, apierror.Validation("Verification outcome must be verified", nil)
	}
	if v.CanonicalRef == "" {
		return nil, apierror.Validation("Verification canonical_ref is required", nil)
	}
	if v.Provider == "" {
		return nil, apierror.Validation("Verification provider is required", nil)
	}
	var receiptAmount int64
	if v.Amount.Valid && v.Amount.Int64 > receiptAmount {
		receiptAmount = v.Amount.Int64
	}
	if v.TotalPaid.Valid && v.TotalPaid.Int64 > receiptAmount {
		receiptAmount = v.TotalPaid.Int64
	}
	if receiptAmount < amountSantim {
		return nil, apierror.Validation("Verification amount is less than payment amount", map[string]any{"verification_amount_santim": receiptAmount})
	}
	return &v, nil
}
