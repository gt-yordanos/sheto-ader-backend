package sales

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/shetoader/backend/internal/identity"
	"github.com/shetoader/backend/internal/money"
	"github.com/shetoader/backend/internal/platform/apierror"
)

type VoidSaleRequest struct {
	Reason string `json:"reason"`
}

func (s *Service) VoidSale(ctx context.Context, principal identity.Principal, saleID uuid.UUID, req VoidSaleRequest) (Sale, error) {
	if req.Reason == "" {
		return Sale{}, apierror.Validation("Reason is required", nil)
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Sale{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var voidedAt *time.Time
	var businessDate time.Time
	err = tx.QueryRow(ctx, `SELECT voided_at, business_date FROM sales WHERE business_id=$1 AND id=$2 FOR UPDATE`, principal.BusinessID, saleID).Scan(&voidedAt, &businessDate)
	if errors.Is(err, pgx.ErrNoRows) {
		return Sale{}, apierror.NotFound("Sale not found")
	}
	if err != nil {
		return Sale{}, err
	}
	if voidedAt != nil {
		sale, err := loadSale(ctx, tx, principal.BusinessID, saleID)
		if err != nil {
			return Sale{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return Sale{}, err
		}
		return sale, nil
	}

	rows, err := tx.Query(ctx, `
		SELECT sp.money_account_id, sp.amount_santim, sp.method, ma.kind
		FROM sale_payments sp
		LEFT JOIN money_accounts ma ON ma.id = sp.money_account_id
		WHERE sp.sale_id=$1 AND sp.business_id=$2
		ORDER BY sp.created_at, sp.id
	`, saleID, principal.BusinessID)
	if err != nil {
		return Sale{}, err
	}
	defer rows.Close()
	type rev struct {
		accountID uuid.UUID
		amount    int64
		bucket    string
	}
	revs := make([]rev, 0)
	for rows.Next() {
		var accountID *uuid.UUID
		var amount int64
		var method string
		var kind *string
		if err := rows.Scan(&accountID, &amount, &method, &kind); err != nil {
			return Sale{}, err
		}
		if method == "credit" || accountID == nil || kind == nil {
			continue
		}
		revs = append(revs, rev{accountID: *accountID, amount: amount, bucket: money.BucketForKind(*kind)})
	}
	if err := rows.Err(); err != nil {
		return Sale{}, err
	}

	ms := money.NewService(nil).WithTx(tx)
	now := time.Now().UTC()
	for i, r := range revs {
		inserted, err := ms.AppendMovement(ctx, money.Movement{
			BusinessID: principal.BusinessID, AccountID: r.accountID, Direction: "out", AmountSantim: r.amount,
			SourceType: money.SourceSaleVoid, SourceID: saleID, LineNo: i, BusinessDate: businessDate, OccurredAt: now,
		})
		if err != nil {
			return Sale{}, err
		}
		if inserted {
			if err := ms.IncrementDailySummary(ctx, principal.BusinessID, businessDate, r.bucket, money.SourceSaleVoid, "out", r.amount); err != nil {
				return Sale{}, err
			}
		}
	}

	_, err = tx.Exec(ctx, `UPDATE sales SET voided_at=$3, voided_by=$4, void_reason=$5 WHERE business_id=$1 AND id=$2 AND voided_at IS NULL`, principal.BusinessID, saleID, now, principal.UserID, req.Reason)
	if err != nil {
		return Sale{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO change_log (business_id, entity, entity_id, op) VALUES ($1,'sale',$2,'void')`, principal.BusinessID, saleID)
	if err != nil {
		return Sale{}, err
	}
	auditID, err := uuid.NewV7()
	if err != nil {
		return Sale{}, err
	}
	after, _ := json.Marshal(map[string]any{"voided_at": now, "voided_by": principal.UserID, "void_reason": req.Reason})
	_, err = tx.Exec(ctx, `INSERT INTO audit_log (id, actor_type, actor_id, action, entity, entity_id, after) VALUES ($1,'user',$2,'sale_void','sale',$3,$4)`, auditID, principal.UserID, saleID.String(), after)
	if err != nil {
		return Sale{}, err
	}

	sale, err := loadSale(ctx, tx, principal.BusinessID, saleID)
	if err != nil {
		return Sale{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Sale{}, err
	}
	return sale, nil
}
