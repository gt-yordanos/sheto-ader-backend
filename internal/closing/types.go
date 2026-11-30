package closing

import (
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shetoader/backend/internal/money"
)

type Service struct {
	db *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service { return &Service{db: pool} }

type CloseRequest struct {
	CountedCashSantim  int64 `json:"counted_cash_santim"`
	OpeningFloatSantim int64 `json:"opening_float_santim"`
}

type CloseResponse struct {
	BusinessID         uuid.UUID            `json:"business_id"`
	BusinessDate       string               `json:"business_date"`
	Expected           money.ExpectedTotals `json:"expected"`
	CountedCashSantim  int64                `json:"counted_cash_santim"`
	VarianceSantim     int64                `json:"variance_santim"`
	OpeningFloatSantim int64                `json:"opening_float_santim"`
	ClosedAt           time.Time            `json:"closed_at"`
}

type ReopenRequest struct {
	Reason string `json:"reason"`
}
