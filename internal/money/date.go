package money

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var (
	addisOnce sync.Once
	addisLoc  *time.Location
	addisErr  error
)

func AddisAbabaLocation() *time.Location {
	addisOnce.Do(func() {
		addisLoc, addisErr = time.LoadLocation("Africa/Addis_Ababa")
	})
	if addisErr != nil || addisLoc == nil {
		return time.UTC
	}
	return addisLoc
}

func (s *Service) BusinessDate(ctx context.Context, businessID uuid.UUID, occurredAt time.Time) (time.Time, error) {
	return businessDate(ctx, s.db, businessID, occurredAt)
}

func (s *TxService) BusinessDate(ctx context.Context, businessID uuid.UUID, occurredAt time.Time) (time.Time, error) {
	return businessDate(ctx, s.db, businessID, occurredAt)
}

func businessDate(ctx context.Context, db dbtx, businessID uuid.UUID, occurredAt time.Time) (time.Time, error) {
	return BusinessDateWithLocation(ctx, db, businessID, occurredAt, AddisAbabaLocation())
}

func BusinessDateWithLocation(ctx context.Context, db dbtx, businessID uuid.UUID, occurredAt time.Time, loc *time.Location) (time.Time, error) {
	if loc == nil {
		loc = time.UTC
	}
	var cutoff time.Time
	err := db.QueryRow(ctx, `SELECT day_cutoff FROM business_settings WHERE business_id = $1`, businessID).Scan(&cutoff)
	if err != nil {
		if err == pgx.ErrNoRows {
			cutoff = time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC)
		} else {
			return time.Time{}, err
		}
	}
	local := occurredAt.In(loc)
	shifted := local.Add(-time.Duration(cutoff.Hour())*time.Hour - time.Duration(cutoff.Minute())*time.Minute - time.Duration(cutoff.Second())*time.Second)
	y, m, d := shifted.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC), nil
}

func (s *Service) IsDayClosed(ctx context.Context, businessID uuid.UUID, businessDate time.Time) (bool, error) {
	return isDayClosed(ctx, s.db, businessID, businessDate)
}

func (s *TxService) IsDayClosed(ctx context.Context, businessID uuid.UUID, businessDate time.Time) (bool, error) {
	return isDayClosed(ctx, s.db, businessID, businessDate)
}

func isDayClosed(ctx context.Context, db dbtx, businessID uuid.UUID, businessDate time.Time) (bool, error) {
	var closed bool
	err := db.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM day_closings
			WHERE business_id = $1 AND business_date = $2 AND reopened_at IS NULL
		)
	`, businessID, businessDate).Scan(&closed)
	return closed, err
}
