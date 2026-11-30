package sales

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/shetoader/backend/internal/identity"
	"github.com/shetoader/backend/internal/money"
	"github.com/shetoader/backend/internal/platform/apierror"
	"github.com/shetoader/backend/internal/platform/idempotency"
)

func (s *Service) CreateSale(ctx context.Context, principal identity.Principal, req CreateSaleRequest) (CreateSaleResult, error) {
	if len(req.Payments) == 0 {
		return CreateSaleResult{}, apierror.Validation("At least one payment is required", nil)
	}
	saleID, err := uuid.NewV7()
	if err != nil {
		return CreateSaleResult{}, err
	}
	if req.ID != nil && *req.ID != uuid.Nil {
		saleID = *req.ID
	}
	occurredAt := time.Now().UTC()
	if req.OccurredAt != nil {
		occurredAt = req.OccurredAt.UTC()
	}
	var total int64
	for _, p := range req.Payments {
		if p.AmountSantim <= 0 {
			return CreateSaleResult{}, apierror.Validation("Payment amount must be positive", nil)
		}
		switch p.Method {
		case "cash", "bank", "credit":
		default:
			return CreateSaleResult{}, apierror.Validation("Invalid payment method", map[string]any{"method": p.Method})
		}
		if p.Method == "credit" {
			if p.MoneyAccountID != nil {
				return CreateSaleResult{}, apierror.Validation("Credit payment cannot have money_account_id", nil)
			}
		} else if p.MoneyAccountID == nil || *p.MoneyAccountID == uuid.Nil {
			return CreateSaleResult{}, apierror.Validation("money_account_id is required", nil)
		}
		total += p.AmountSantim
	}
	if total != req.TotalSantim || req.TotalSantim <= 0 {
		return CreateSaleResult{}, apierror.Validation("Total must equal sum of payments", nil)
	}

	hashOccurredAt := occurredAt
	if req.OccurredAt == nil {
		hashOccurredAt = time.Time{}
	}
	canonical, err := canonicalSalePayload(saleID, principal.BusinessID, hashOccurredAt, req)
	if err != nil {
		return CreateSaleResult{}, err
	}
	hash, err := idempotency.HashRequest(canonical)
	if err != nil {
		return CreateSaleResult{}, err
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return CreateSaleResult{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	ms := money.NewService(nil).WithTx(tx)
	businessDate, err := ms.BusinessDate(ctx, principal.BusinessID, occurredAt)
	if err != nil {
		return CreateSaleResult{}, err
	}
	if err := s.enforceDayRules(ctx, tx, principal, businessDate, occurredAt, req.LateEntry); err != nil {
		return CreateSaleResult{}, err
	}

	existing, found, err := getSaleByID(ctx, tx, principal.BusinessID, saleID)
	if err != nil {
		return CreateSaleResult{}, err
	}
	if found {
		if !bytesEqual(existing.PayloadHash, hash) {
			return CreateSaleResult{}, apierror.New(http.StatusConflict, "IDEMPOTENCY_MISMATCH", "Sale ID was used with a different request", nil, nil)
		}
		sale, err := loadSale(ctx, tx, principal.BusinessID, saleID)
		if err != nil {
			return CreateSaleResult{}, err
		}
		_ = tx.Rollback(ctx)
		return CreateSaleResult{Sale: sale, Replay: true}, nil
	}

	note := trimPtr(req.Note)
	var insertedSaleID uuid.UUID
	err = tx.QueryRow(ctx, `
		INSERT INTO sales (id, business_id, user_id, business_date, occurred_at, total_santim, note, payload_hash, late_entry)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (id) DO NOTHING
		RETURNING id
	`, saleID, principal.BusinessID, principal.UserID, businessDate, occurredAt, req.TotalSantim, note, hash, req.LateEntry).Scan(&insertedSaleID)
	if errors.Is(err, pgx.ErrNoRows) {
		existing2, found2, ferr := getSaleByID(ctx, tx, principal.BusinessID, saleID)
		if ferr != nil {
			return CreateSaleResult{}, ferr
		}
		if !found2 || !bytesEqual(existing2.PayloadHash, hash) {
			return CreateSaleResult{}, apierror.New(http.StatusConflict, "IDEMPOTENCY_MISMATCH", "Sale ID was used with a different request", nil, nil)
		}
		sale, lerr := loadSale(ctx, tx, principal.BusinessID, saleID)
		if lerr != nil {
			return CreateSaleResult{}, lerr
		}
		_ = tx.Rollback(ctx)
		return CreateSaleResult{Sale: sale, Replay: true}, nil
	}
	if err != nil {
		return CreateSaleResult{}, err
	}

	paymentsOut := make([]SalePayment, 0, len(req.Payments))
	for i, p := range req.Payments {
		paymentID, err := uuid.NewV7()
		if err != nil {
			return CreateSaleResult{}, err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO sale_payments (id, sale_id, business_id, method, money_account_id, amount_santim, verification_state)
			VALUES ($1,$2,$3,$4,$5,$6,'none')
		`, paymentID, saleID, principal.BusinessID, p.Method, p.MoneyAccountID, p.AmountSantim); err != nil {
			return CreateSaleResult{}, err
		}
		paymentsOut = append(paymentsOut, SalePayment{
			ID:                paymentID,
			SaleID:            saleID,
			Method:            p.Method,
			MoneyAccountID:    p.MoneyAccountID,
			AmountSantim:      p.AmountSantim,
			VerificationState: "none",
		})
		if p.Method == "credit" {
			continue
		}
		var kind string
		err = tx.QueryRow(ctx, `SELECT kind FROM money_accounts WHERE id=$1 AND business_id=$2 AND active=true`, *p.MoneyAccountID, principal.BusinessID).Scan(&kind)
		if errors.Is(err, pgx.ErrNoRows) {
			return CreateSaleResult{}, apierror.Validation("Invalid money_account_id", map[string]any{"money_account_id": p.MoneyAccountID})
		}
		if err != nil {
			return CreateSaleResult{}, err
		}
		if (p.Method == "cash" && kind != "cash") || (p.Method == "bank" && kind != "bank" && kind != "wallet") {
			return CreateSaleResult{}, apierror.Validation("Invalid money account for payment method", map[string]any{"money_account_id": p.MoneyAccountID, "method": p.Method})
		}
		bucket := money.BucketForKind(kind)
		inserted, err := ms.AppendMovement(ctx, money.Movement{
			BusinessID: principal.BusinessID, AccountID: *p.MoneyAccountID, Direction: "in", AmountSantim: p.AmountSantim,
			SourceType: money.SourceSale, SourceID: saleID, LineNo: i, BusinessDate: businessDate, OccurredAt: occurredAt,
		})
		if err != nil {
			return CreateSaleResult{}, err
		}
		if inserted {
			if err := ms.IncrementDailySummary(ctx, principal.BusinessID, businessDate, bucket, money.SourceSale, "in", p.AmountSantim); err != nil {
				return CreateSaleResult{}, err
			}
		}
	}

	if _, err := tx.Exec(ctx, `INSERT INTO change_log (business_id, entity, entity_id, op) VALUES ($1,'sale',$2,'create')`, principal.BusinessID, saleID); err != nil {
		return CreateSaleResult{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return CreateSaleResult{}, err
	}
	return CreateSaleResult{Sale: Sale{
		ID:           saleID,
		BusinessID:   principal.BusinessID,
		UserID:       principal.UserID,
		BusinessDate: businessDate.Format("2006-01-02"),
		OccurredAt:   occurredAt,
		TotalSantim:  req.TotalSantim,
		Note:         note,
		LateEntry:    req.LateEntry,
		CreatedAt:    time.Now().UTC(),
		Payments:     paymentsOut,
	}, Replay: false}, nil
}

type saleRow struct {
	PayloadHash []byte
}

func getSaleByID(ctx context.Context, db dbtx, businessID, saleID uuid.UUID) (saleRow, bool, error) {
	var r saleRow
	err := db.QueryRow(ctx, `SELECT payload_hash FROM sales WHERE business_id=$1 AND id=$2`, businessID, saleID).Scan(&r.PayloadHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return saleRow{}, false, nil
	}
	if err != nil {
		return saleRow{}, false, err
	}
	return r, true, nil
}

func canonicalSalePayload(saleID, businessID uuid.UUID, occurredAt time.Time, req CreateSaleRequest) ([]byte, error) {
	type p struct {
		Method         string     `json:"method"`
		MoneyAccountID *uuid.UUID `json:"money_account_id"`
		AmountSantim   int64      `json:"amount_santim"`
	}
	payload := struct {
		ID          uuid.UUID `json:"id"`
		BusinessID  uuid.UUID `json:"business_id"`
		OccurredAt  string    `json:"occurred_at"`
		TotalSantim int64     `json:"total_santim"`
		Note        *string   `json:"note,omitempty"`
		LateEntry   bool      `json:"late_entry"`
		Payments    []p       `json:"payments"`
	}{ID: saleID, BusinessID: businessID, OccurredAt: occurredAt.UTC().Format(time.RFC3339Nano), TotalSantim: req.TotalSantim, Note: trimPtr(req.Note), LateEntry: req.LateEntry}
	for _, item := range req.Payments {
		payload.Payments = append(payload.Payments, p(item))
	}
	return json.Marshal(payload)
}

func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func trimPtr(v *string) *string {
	if v == nil {
		return nil
	}
	t := *v
	if t == "" {
		return nil
	}
	return &t
}
