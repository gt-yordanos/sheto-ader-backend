package money

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *Service) AppendMovement(ctx context.Context, m Movement) (bool, error) {
	return appendMovement(ctx, s.db, m)
}

func (s *TxService) AppendMovement(ctx context.Context, m Movement) (bool, error) {
	return appendMovement(ctx, s.db, m)
}

func appendMovement(ctx context.Context, db dbtx, m Movement) (bool, error) {
	if m.ID == uuid.Nil {
		id, err := uuid.NewV7()
		if err != nil {
			return false, err
		}
		m.ID = id
	}
	if m.OccurredAt.IsZero() {
		m.OccurredAt = time.Now().UTC()
	}
	var insertedID uuid.UUID
	err := db.QueryRow(ctx, `
		INSERT INTO money_movements (
			id, business_id, account_id, direction, amount_santim, source_type, source_id, line_no, business_date, occurred_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (source_type, source_id, line_no) DO NOTHING
		RETURNING id
	`, m.ID, m.BusinessID, m.AccountID, m.Direction, m.AmountSantim, m.SourceType, m.SourceID, m.LineNo, m.BusinessDate, m.OccurredAt).Scan(&insertedID)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (s *TxService) IncrementDailySummary(ctx context.Context, businessID uuid.UUID, businessDate time.Time, bucket, sourceType, direction string, amountSantim int64) error {
	return incrementDailySummary(ctx, s.db, businessID, businessDate, bucket, sourceType, direction, amountSantim)
}

func incrementDailySummary(ctx context.Context, db dbtx, businessID uuid.UUID, businessDate time.Time, bucket, sourceType, direction string, amountSantim int64) error {
	inAmt := int64(0)
	outAmt := int64(0)
	if direction == "in" {
		inAmt = amountSantim
	} else {
		outAmt = amountSantim
	}
	_, err := db.Exec(ctx, `
		INSERT INTO daily_summaries (business_id, business_date, bucket, source_type, in_santim, out_santim, movement_count)
		VALUES ($1,$2,$3,$4,$5,$6,1)
		ON CONFLICT (business_id, business_date, bucket, source_type)
		DO UPDATE SET
			in_santim = daily_summaries.in_santim + EXCLUDED.in_santim,
			out_santim = daily_summaries.out_santim + EXCLUDED.out_santim,
			movement_count = daily_summaries.movement_count + 1
	`, businessID, businessDate, bucket, sourceType, inAmt, outAmt)
	return err
}

func (s *Service) Reconcile(ctx context.Context, since time.Time) (int64, error) {
	const query = `
		WITH computed AS (
			SELECT
				mm.business_id,
				mm.business_date,
				CASE ma.kind
					WHEN 'cash' THEN 'cash'
					WHEN 'bank' THEN 'bank'
					WHEN 'wallet' THEN 'wallet'
					WHEN 'credit' THEN 'credit'
					ELSE 'external'
				END AS bucket,
				mm.source_type,
				SUM(CASE WHEN mm.direction = 'in' THEN mm.amount_santim ELSE 0 END) AS in_santim,
				SUM(CASE WHEN mm.direction = 'out' THEN mm.amount_santim ELSE 0 END) AS out_santim,
				COUNT(*)::bigint AS movement_count
			FROM money_movements mm
			JOIN money_accounts ma ON ma.id = mm.account_id
			WHERE mm.business_date >= $1
			GROUP BY mm.business_id, mm.business_date, bucket, mm.source_type
		), stale AS (
			DELETE FROM daily_summaries ds
			WHERE ds.business_date >= $1
			  AND NOT EXISTS (
				SELECT 1 FROM computed c
				WHERE c.business_id = ds.business_id
				  AND c.business_date = ds.business_date
				  AND c.bucket = ds.bucket
				  AND c.source_type = ds.source_type
			  )
			RETURNING 1
		), upserted AS (
			INSERT INTO daily_summaries (business_id, business_date, bucket, source_type, in_santim, out_santim, movement_count)
			SELECT business_id, business_date, bucket, source_type, in_santim, out_santim, movement_count
			FROM computed
			ON CONFLICT (business_id, business_date, bucket, source_type)
			DO UPDATE SET
				in_santim = EXCLUDED.in_santim,
				out_santim = EXCLUDED.out_santim,
				movement_count = EXCLUDED.movement_count
			RETURNING 1
		)
		SELECT COUNT(*) FROM (SELECT 1 FROM stale UNION ALL SELECT 1 FROM upserted) rows
	`
	var count int64
	err := s.db.QueryRow(ctx, query, since).Scan(&count)
	return count, err
}
