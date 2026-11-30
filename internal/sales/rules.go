package sales

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/shetoader/backend/internal/identity"
	"github.com/shetoader/backend/internal/money"
	"github.com/shetoader/backend/internal/platform/apierror"
)

func (s *Service) enforceDayRules(ctx context.Context, db dbtx, principal identity.Principal, businessDate time.Time, occurredAt time.Time, lateEntry bool) error {
	var closed bool
	err := db.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM day_closings WHERE business_id=$1 AND business_date=$2 AND reopened_at IS NULL
		)
	`, principal.BusinessID, businessDate).Scan(&closed)
	if err != nil {
		return err
	}
	if closed {
		if !lateEntry || !principal.Can(identity.PermissionLateEntry) {
			return apierror.New(409, "DAY_CLOSED", "Business day is closed", nil, nil)
		}
	}
	if lateEntry || closed {
		nowDate, err := currentBusinessDate(ctx, db, principal.BusinessID, time.Now().UTC())
		if err != nil {
			return err
		}
		days := int(nowDate.Sub(businessDate).Hours() / 24)
		if days < 0 {
			days = 0
		}
		if days > s.lateMaxDays {
			return apierror.New(422, "LATE_ENTRY_TOO_OLD", "Late entry exceeds allowed window", map[string]any{"max_days": s.lateMaxDays}, nil)
		}
	}
	return nil
}

func currentBusinessDate(ctx context.Context, db dbtx, businessID uuid.UUID, now time.Time) (time.Time, error) {
	return money.BusinessDateWithLocation(ctx, db, businessID, now, money.AddisAbabaLocation())
}
