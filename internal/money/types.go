package money

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	BucketCash     = "cash"
	BucketBank     = "bank"
	BucketWallet   = "wallet"
	BucketCredit   = "credit"
	BucketExternal = "external"

	SourceSale           = "sale"
	SourceSaleVoid       = "sale_void"
	SourceCreditPayment  = "credit_payment"
	SourceCreditReversal = "credit_reversal"
	SourceAdjustment     = "adjustment"
)

type dbtx interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

type Service struct {
	db *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{db: pool}
}

type Account struct {
	ID           uuid.UUID `json:"id"`
	BusinessID   uuid.UUID `json:"business_id"`
	Kind         string    `json:"kind"`
	ProviderCode *string   `json:"provider_code"`
	Label        string    `json:"label"`
	HolderName   *string   `json:"holder_name"`
	AcctLast4    *string   `json:"acct_last4"`
	Phone        *string   `json:"phone"`
	Active       bool      `json:"active"`
	CreatedAt    time.Time `json:"created_at"`
}

type Movement struct {
	ID           uuid.UUID
	BusinessID   uuid.UUID
	AccountID    uuid.UUID
	Direction    string
	AmountSantim int64
	SourceType   string
	SourceID     uuid.UUID
	LineNo       int
	BusinessDate time.Time
	OccurredAt   time.Time
}

type DayCutoff struct {
	Cutoff time.Duration
}

func (s *Service) WithTx(tx pgx.Tx) *TxService {
	return &TxService{db: tx}
}

type TxService struct {
	db dbtx
}

func BucketForKind(kind string) string {
	switch kind {
	case BucketBank:
		return BucketBank
	case BucketWallet:
		return BucketWallet
	case BucketCash:
		return BucketCash
	default:
		return BucketExternal
	}
}
