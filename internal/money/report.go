package money

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type DayReport struct {
	Date               string           `json:"date"`
	Expected           ExpectedTotals   `json:"expected"`
	UnverifiedPayments []UnverifiedItem `json:"unverified_payments"`
}

type ExpectedTotals struct {
	CashInSantim      int64 `json:"cash_in_santim"`
	CashOutSantim     int64 `json:"cash_out_santim"`
	CashNetSantim     int64 `json:"cash_net_santim"`
	BankInSantim      int64 `json:"bank_in_santim"`
	BankOutSantim     int64 `json:"bank_out_santim"`
	WalletInSantim    int64 `json:"wallet_in_santim"`
	WalletOutSantim   int64 `json:"wallet_out_santim"`
	CreditInSantim    int64 `json:"credit_in_santim"`
	CreditOutSantim   int64 `json:"credit_out_santim"`
	ExternalInSantim  int64 `json:"external_in_santim"`
	ExternalOutSantim int64 `json:"external_out_santim"`
}

type UnverifiedItem struct {
	PaymentID         uuid.UUID  `json:"payment_id"`
	SaleID            uuid.UUID  `json:"sale_id"`
	MoneyAccountID    *uuid.UUID `json:"money_account_id"`
	AmountSantim      int64      `json:"amount_santim"`
	VerificationState string     `json:"verification_state"`
}

func (s *Service) DayReport(ctx context.Context, businessID uuid.UUID, date time.Time) (DayReport, error) {
	return dayReport(ctx, s.db, businessID, date)
}

func dayReport(ctx context.Context, db dbtx, businessID uuid.UUID, date time.Time) (DayReport, error) {
	rows, err := db.Query(ctx, `
		SELECT bucket, in_santim, out_santim
		FROM daily_summaries
		WHERE business_id = $1 AND business_date = $2
	`, businessID, date)
	if err != nil {
		return DayReport{}, err
	}
	defer rows.Close()
	var totals ExpectedTotals
	for rows.Next() {
		var bucket string
		var inAmt, outAmt int64
		if err := rows.Scan(&bucket, &inAmt, &outAmt); err != nil {
			return DayReport{}, err
		}
		switch bucket {
		case BucketCash:
			totals.CashInSantim += inAmt
			totals.CashOutSantim += outAmt
		case BucketBank:
			totals.BankInSantim += inAmt
			totals.BankOutSantim += outAmt
		case BucketWallet:
			totals.WalletInSantim += inAmt
			totals.WalletOutSantim += outAmt
		case BucketCredit:
			totals.CreditInSantim += inAmt
			totals.CreditOutSantim += outAmt
		case BucketExternal:
			totals.ExternalInSantim += inAmt
			totals.ExternalOutSantim += outAmt
		}
	}
	if err := rows.Err(); err != nil {
		return DayReport{}, err
	}
	totals.CashNetSantim = totals.CashInSantim - totals.CashOutSantim

	urows, err := db.Query(ctx, `
		SELECT sp.id, sp.sale_id, sp.money_account_id, sp.amount_santim, sp.verification_state
		FROM sale_payments sp
		JOIN sales s ON s.id = sp.sale_id
		WHERE sp.business_id = $1 AND s.business_date = $2
		  AND sp.verification_state IN ('unverified','pending')
		ORDER BY sp.created_at, sp.id
	`, businessID, date)
	if err != nil {
		return DayReport{}, err
	}
	defer urows.Close()
	unverified := make([]UnverifiedItem, 0)
	for urows.Next() {
		var item UnverifiedItem
		if err := urows.Scan(&item.PaymentID, &item.SaleID, &item.MoneyAccountID, &item.AmountSantim, &item.VerificationState); err != nil {
			return DayReport{}, err
		}
		unverified = append(unverified, item)
	}
	if err := urows.Err(); err != nil {
		return DayReport{}, err
	}
	return DayReport{Date: date.Format("2006-01-02"), Expected: totals, UnverifiedPayments: unverified}, nil
}

func (r DayReport) ExpectedJSON() ([]byte, error) {
	return json.Marshal(r.Expected)
}

func ParseDate(value string) (time.Time, error) {
	t, err := time.Parse("2006-01-02", value)
	if err != nil {
		return time.Time{}, err
	}
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), nil
}

func IsClosed(ctx context.Context, db dbtx, businessID uuid.UUID, date time.Time) (bool, error) {
	var closed bool
	err := db.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM day_closings WHERE business_id=$1 AND business_date=$2 AND reopened_at IS NULL
		)
	`, businessID, date).Scan(&closed)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	return closed, err
}
func (s *TxService) DayReport(ctx context.Context, businessID uuid.UUID, date time.Time) (DayReport, error) {
	return dayReport(ctx, s.db, businessID, date)
}
