package credit

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/shetoader/backend/internal/identity"
	"github.com/shetoader/backend/internal/money"
	"github.com/shetoader/backend/internal/platform/apierror"
)

func (s *Service) Reverse(ctx context.Context, principal identity.Principal, creditID uuid.UUID, req ReverseRequest) (CreditEntry, error) {
	if req.EntryID == uuid.Nil {
		return CreditEntry{}, apierror.Validation("entry_id is required", nil)
	}
	entryID, err := newEntryID(req.ID)
	if err != nil {
		return CreditEntry{}, err
	}
	occurredAt := time.Now().UTC()
	if req.OccurredAt != nil {
		occurredAt = req.OccurredAt.UTC()
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return CreditEntry{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var balance int64
	var principalAmount int64
	err = tx.QueryRow(ctx, `
		SELECT balance_santim, principal_santim
		FROM credits WHERE id=$1 AND business_id=$2
		FOR UPDATE
	`, creditID, principal.BusinessID).Scan(&balance, &principalAmount)
	if errors.Is(err, pgx.ErrNoRows) {
		return CreditEntry{}, apierror.NotFound("Credit not found")
	}
	if err != nil {
		return CreditEntry{}, err
	}

	var originalAmount int64
	var method sql.NullString
	var accountID uuid.NullUUID
	err = tx.QueryRow(ctx, `
		SELECT amount_santim, method, money_account_id
		FROM credit_entries
		WHERE id=$1 AND credit_id=$2 AND business_id=$3 AND kind='payment'
		FOR UPDATE
	`, req.EntryID, creditID, principal.BusinessID).Scan(&originalAmount, &method, &accountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return CreditEntry{}, apierror.NotFound("Payment entry not found")
	}
	if err != nil {
		return CreditEntry{}, err
	}
	if !method.Valid || !accountID.Valid || accountID.UUID == uuid.Nil {
		return CreditEntry{}, apierror.Validation("Payment entry has no money account", nil)
	}

	var accountKind string
	err = tx.QueryRow(ctx, `
		SELECT kind FROM money_accounts WHERE id=$1 AND business_id=$2
	`, accountID.UUID, principal.BusinessID).Scan(&accountKind)
	if errors.Is(err, pgx.ErrNoRows) {
		return CreditEntry{}, apierror.Validation("Invalid money account on payment entry", nil)
	}
	if err != nil {
		return CreditEntry{}, err
	}
	bucket := money.BucketForKind(accountKind)
	if bucket != money.BucketCash && bucket != money.BucketBank {
		return CreditEntry{}, apierror.Validation("Credit reversals require a cash or bank account", nil)
	}
	if accountKind != method.String {
		return CreditEntry{}, apierror.Validation("Invalid money account on payment entry", nil)
	}

	var alreadyReversed int64
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(SUM(amount_santim),0)
		FROM credit_entries WHERE reverses_entry_id=$1 AND kind='reversal'
	`, req.EntryID).Scan(&alreadyReversed); err != nil {
		return CreditEntry{}, err
	}
	reversalAmount := originalAmount
	if req.AmountSantim != nil {
		reversalAmount = *req.AmountSantim
	}
	if reversalAmount <= 0 {
		return CreditEntry{}, apierror.Validation("Reversal amount must be positive", nil)
	}
	if reversalAmount > originalAmount-alreadyReversed {
		return CreditEntry{}, apierror.Validation("Reversal exceeds payment amount", map[string]any{"remaining_santim": originalAmount - alreadyReversed})
	}
	balanceAfter := balance + reversalAmount
	if balanceAfter > principalAmount {
		return CreditEntry{}, apierror.Validation("Reversal exceeds credited principal", map[string]any{"principal_santim": principalAmount})
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO credit_entries (
			id, credit_id, business_id, kind, amount_santim, balance_after_santim,
			method, money_account_id, reverses_entry_id, by_user, occurred_at
		) VALUES ($1,$2,$3,'reversal',$4,$5,$6,$7,$8,$9,$10)
	`, entryID, creditID, principal.BusinessID, reversalAmount, balanceAfter,
		method.String, accountID.UUID, req.EntryID, principal.UserID, occurredAt)
	if err != nil {
		if isUniqueViolation(err) {
			return CreditEntry{}, apierror.New(http.StatusConflict, "IDEMPOTENCY_MISMATCH", "Credit entry ID was already used", nil, nil)
		}
		return CreditEntry{}, err
	}

	newStatus := "partial"
	if balanceAfter == principalAmount {
		newStatus = "open"
	}
	tag, err := tx.Exec(ctx, `
		UPDATE credits SET balance_santim=$3, status=$4
		WHERE id=$1 AND business_id=$2 AND balance_santim=$5
	`, creditID, principal.BusinessID, balanceAfter, newStatus, balance)
	if err != nil {
		return CreditEntry{}, err
	}
	if tag.RowsAffected() != 1 {
		return CreditEntry{}, apierror.Validation("Credit balance changed during reversal", nil)
	}

	ms := money.NewService(nil).WithTx(tx)
	businessDate, err := ms.BusinessDate(ctx, principal.BusinessID, occurredAt)
	if err != nil {
		return CreditEntry{}, err
	}
	inserted, err := ms.AppendMovement(ctx, money.Movement{
		BusinessID:   principal.BusinessID,
		AccountID:    accountID.UUID,
		Direction:    "out",
		AmountSantim: reversalAmount,
		SourceType:   money.SourceCreditReversal,
		SourceID:     entryID,
		BusinessDate: businessDate,
		OccurredAt:   occurredAt,
	})
	if err != nil {
		return CreditEntry{}, err
	}
	if inserted {
		if err := ms.IncrementDailySummary(ctx, principal.BusinessID, businessDate, bucket, money.SourceCreditReversal, "out", reversalAmount); err != nil {
			return CreditEntry{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return CreditEntry{}, err
	}
	return loadEntry(ctx, s.db, principal.BusinessID, entryID)
}
