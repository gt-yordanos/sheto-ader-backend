package sales

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *Service) GetSale(ctx context.Context, businessID, saleID uuid.UUID) (Sale, error) {
	return loadSale(ctx, s.db, businessID, saleID)
}

func loadSale(ctx context.Context, db dbtx, businessID, saleID uuid.UUID) (Sale, error) {
	var sale Sale
	var businessDate time.Time
	err := db.QueryRow(ctx, `
		SELECT id, business_id, user_id, business_date, occurred_at, total_santim, note, late_entry, voided_at, void_reason, created_at
		FROM sales WHERE business_id=$1 AND id=$2
	`, businessID, saleID).Scan(&sale.ID, &sale.BusinessID, &sale.UserID, &businessDate, &sale.OccurredAt, &sale.TotalSantim, &sale.Note, &sale.LateEntry, &sale.VoidedAt, &sale.VoidReason, &sale.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Sale{}, err
	}
	if err != nil {
		return Sale{}, err
	}
	sale.BusinessDate = businessDate.Format("2006-01-02")
	rows, err := db.Query(ctx, `
		SELECT id, sale_id, method, money_account_id, amount_santim, verification_state
		FROM sale_payments WHERE sale_id=$1 ORDER BY created_at, id
	`, saleID)
	if err != nil {
		return Sale{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var p SalePayment
		if err := rows.Scan(&p.ID, &p.SaleID, &p.Method, &p.MoneyAccountID, &p.AmountSantim, &p.VerificationState); err != nil {
			return Sale{}, err
		}
		sale.Payments = append(sale.Payments, p)
	}
	if err := rows.Err(); err != nil {
		return Sale{}, err
	}
	return sale, nil
}

func (s *Service) ListSales(ctx context.Context, businessID uuid.UUID, limit int, cursor string) (listSalesResponse, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	args := []any{businessID}
	query := `
		SELECT id, business_id, user_id, business_date, occurred_at, total_santim, note, late_entry, voided_at, void_reason, created_at
		FROM sales WHERE business_id=$1
	`
	if cursor != "" {
		ct, cid, err := decodeCursor(cursor)
		if err != nil {
			return listSalesResponse{}, err
		}
		args = append(args, ct, cid)
		query += " AND (created_at, id) < ($2,$3)"
	}
	args = append(args, limit+1)
	query += " ORDER BY created_at DESC, id DESC LIMIT $" + itoa(len(args))
	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return listSalesResponse{}, err
	}
	defer rows.Close()
	sales := make([]Sale, 0)
	for rows.Next() {
		var sale Sale
		var bd time.Time
		if err := rows.Scan(&sale.ID, &sale.BusinessID, &sale.UserID, &bd, &sale.OccurredAt, &sale.TotalSantim, &sale.Note, &sale.LateEntry, &sale.VoidedAt, &sale.VoidReason, &sale.CreatedAt); err != nil {
			return listSalesResponse{}, err
		}
		sale.BusinessDate = bd.Format("2006-01-02")
		sales = append(sales, sale)
	}
	if err := rows.Err(); err != nil {
		return listSalesResponse{}, err
	}
	next := ""
	if len(sales) > limit {
		last := sales[limit-1]
		next = encodeCursor(last.CreatedAt, last.ID)
		sales = sales[:limit]
	}
	for i := range sales {
		payments, err := s.listPayments(ctx, sales[i].ID)
		if err != nil {
			return listSalesResponse{}, err
		}
		sales[i].Payments = payments
	}
	return listSalesResponse{Sales: sales, NextCursor: next}, nil
}

func (s *Service) listPayments(ctx context.Context, saleID uuid.UUID) ([]SalePayment, error) {
	rows, err := s.db.Query(ctx, `SELECT id, sale_id, method, money_account_id, amount_santim, verification_state FROM sale_payments WHERE sale_id=$1 ORDER BY created_at, id`, saleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]SalePayment, 0)
	for rows.Next() {
		var p SalePayment
		if err := rows.Scan(&p.ID, &p.SaleID, &p.Method, &p.MoneyAccountID, &p.AmountSantim, &p.VerificationState); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func encodeCursor(t time.Time, id uuid.UUID) string {
	return t.UTC().Format(time.RFC3339Nano) + "|" + id.String()
}

func decodeCursor(c string) (time.Time, uuid.UUID, error) {
	for i := len(c) - 1; i >= 0; i-- {
		if c[i] == '|' {
			t, err := time.Parse(time.RFC3339Nano, c[:i])
			if err != nil {
				return time.Time{}, uuid.Nil, err
			}
			id, err := uuid.Parse(c[i+1:])
			return t, id, err
		}
	}
	return time.Time{}, uuid.Nil, errors.New("invalid cursor")
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
