package credit

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Service struct {
	db *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{db: pool}
}

type dbtx interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

type CreateRequest struct {
	ID              *uuid.UUID `json:"id"`
	CustomerID      uuid.UUID  `json:"customer_id"`
	PrincipalSantim int64      `json:"principal_santim"`
	IssuedOn        string     `json:"issued_on"`
	DueOn           string     `json:"due_on"`
}

type PayRequest struct {
	ID             *uuid.UUID `json:"id"`
	Method         string     `json:"method"`
	MoneyAccountID *uuid.UUID `json:"money_account_id"`
	AmountSantim   int64      `json:"amount_santim"`
	OccurredAt     *time.Time `json:"occurred_at"`
	VerificationID *uuid.UUID `json:"verification_id"`
}

type ReverseRequest struct {
	ID           *uuid.UUID `json:"id"`
	EntryID      uuid.UUID  `json:"entry_id"`
	AmountSantim *int64     `json:"amount_santim"`
	OccurredAt   *time.Time `json:"occurred_at"`
}

type Credit struct {
	ID              uuid.UUID  `json:"id"`
	BusinessID      uuid.UUID  `json:"business_id"`
	CustomerID      uuid.UUID  `json:"customer_id"`
	SaleID          *uuid.UUID `json:"sale_id"`
	PrincipalSantim int64      `json:"principal_santim"`
	BalanceSantim   int64      `json:"balance_santim"`
	IssuedOn        time.Time  `json:"issued_on"`
	DueOn           *time.Time `json:"due_on"`
	Status          string     `json:"status"`
	CreatedAt       time.Time  `json:"created_at"`
}

type CreditEntry struct {
	ID                 uuid.UUID  `json:"id"`
	CreditID           uuid.UUID  `json:"credit_id"`
	BusinessID         uuid.UUID  `json:"business_id"`
	Kind               string     `json:"kind"`
	AmountSantim       int64      `json:"amount_santim"`
	BalanceAfterSantim int64      `json:"balance_after_santim"`
	Method             *string    `json:"method"`
	MoneyAccountID     *uuid.UUID `json:"money_account_id"`
	VerificationID     *uuid.UUID `json:"verification_id"`
	ReversesEntryID    *uuid.UUID `json:"reverses_entry_id"`
	ByUser             uuid.UUID  `json:"by_user"`
	OccurredAt         time.Time  `json:"occurred_at"`
	CreatedAt          time.Time  `json:"created_at"`
}

type Statement struct {
	Credit  Credit        `json:"credit"`
	Entries []CreditEntry `json:"entries"`
}

type AgingBucket struct {
	Bucket        string `json:"bucket"`
	CreditCount   int64  `json:"credit_count"`
	BalanceSantim int64  `json:"balance_santim"`
}

type AgingReport struct {
	Buckets            []AgingBucket `json:"buckets"`
	TotalBalanceSantim int64         `json:"total_balance_santim"`
}

func newEntryID(requested *uuid.UUID) (uuid.UUID, error) {
	if requested != nil && *requested != uuid.Nil {
		return *requested, nil
	}
	return uuid.NewV7()
}

func isUniqueViolation(err error) bool {
	var pgErr interface{ SQLState() string }
	return errors.As(err, &pgErr) && pgErr.SQLState() == "23505"
}
