package sales

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Service struct {
	db          *pgxpool.Pool
	lateMaxDays int
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{db: pool, lateMaxDays: 7}
}

func NewServiceWithConfig(pool *pgxpool.Pool, lateMaxDays int) *Service {
	if lateMaxDays <= 0 {
		lateMaxDays = 7
	}
	return &Service{db: pool, lateMaxDays: lateMaxDays}
}

type dbtx interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

type PaymentRequest struct {
	Method         string     `json:"method"`
	MoneyAccountID *uuid.UUID `json:"money_account_id"`
	AmountSantim   int64      `json:"amount_santim"`
}

type CreateSaleRequest struct {
	ID          *uuid.UUID       `json:"id"`
	OccurredAt  *time.Time       `json:"occurred_at"`
	TotalSantim int64            `json:"total_santim"`
	Note        *string          `json:"note"`
	LateEntry   bool             `json:"late_entry"`
	Payments    []PaymentRequest `json:"payments"`
}

type SalePayment struct {
	ID                uuid.UUID  `json:"id"`
	SaleID            uuid.UUID  `json:"sale_id"`
	Method            string     `json:"method"`
	MoneyAccountID    *uuid.UUID `json:"money_account_id"`
	AmountSantim      int64      `json:"amount_santim"`
	VerificationState string     `json:"verification_state"`
}

type Sale struct {
	ID           uuid.UUID     `json:"id"`
	BusinessID   uuid.UUID     `json:"business_id"`
	UserID       uuid.UUID     `json:"user_id"`
	BusinessDate string        `json:"business_date"`
	OccurredAt   time.Time     `json:"occurred_at"`
	TotalSantim  int64         `json:"total_santim"`
	Note         *string       `json:"note"`
	LateEntry    bool          `json:"late_entry"`
	VoidedAt     *time.Time    `json:"voided_at"`
	VoidReason   *string       `json:"void_reason"`
	CreatedAt    time.Time     `json:"created_at"`
	Payments     []SalePayment `json:"payments"`
}

type CreateSaleResult struct {
	Sale   Sale
	Replay bool
}

type listSalesResponse struct {
	Sales      []Sale `json:"sales"`
	NextCursor string `json:"next_cursor,omitempty"`
}
