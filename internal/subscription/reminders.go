package subscription

import (
	"context"
	"crypto/sha256"
	"log"
	"time"

	"github.com/google/uuid"
)

const reminderEndpoint = "subscription_reminder"

type reminderKind struct {
	name string
	days float64
}

func (s *Service) GenerateReminders(ctx context.Context) (int, error) {
	if s == nil || s.pool == nil {
		return 0, serviceUnavailable()
	}
	now := time.Now().UTC()
	rows, err := s.pool.Query(ctx, `
SELECT s.id, s.business_id, s.ends_at
FROM subscriptions s
WHERE s.ends_at > now() AND s.ends_at <= now() + interval '8 days'
  AND NOT EXISTS (
    SELECT 1 FROM subscriptions newer
    WHERE newer.business_id = s.business_id
      AND (newer.ends_at > s.ends_at
           OR (newer.ends_at = s.ends_at AND newer.created_at > s.created_at)
           OR (newer.ends_at = s.ends_at AND newer.created_at = s.created_at AND newer.id > s.id))
  )
ORDER BY s.ends_at`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	type target struct {
		subscriptionID uuid.UUID
		businessID     uuid.UUID
		endsAt         time.Time
	}
	targets := make([]target, 0)
	for rows.Next() {
		var item target
		if err := rows.Scan(&item.subscriptionID, &item.businessID, &item.endsAt); err != nil {
			return 0, err
		}
		targets = append(targets, item)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	kinds := []reminderKind{{name: "7d", days: 7}, {name: "3d", days: 3}, {name: "1d", days: 1}}
	emitted := 0
	for _, item := range targets {
		days := item.endsAt.Sub(now).Hours() / 24
		for _, kind := range kinds {
			if days > kind.days+1 || days <= kind.days-1 {
				continue
			}
			key := item.subscriptionID.String() + ":" + kind.name
			hash := sha256.Sum256([]byte(key))
			tag, err := s.pool.Exec(ctx, `
INSERT INTO idempotency_keys (scope_id, key, endpoint, request_hash, state, resp_status, resp_body)
VALUES ($1, $2, $3, $4, 'done', 200, '{}'::jsonb)
ON CONFLICT (scope_id, key) DO NOTHING`, item.businessID, key, reminderEndpoint, hash[:])
			if err != nil {
				return emitted, err
			}
			if tag.RowsAffected() == 1 {
				emitted++
				log.Printf("subscription_reminder business_id=%s subscription_id=%s kind=%s", item.businessID, item.subscriptionID, kind.name)
			}
		}
	}
	return emitted, nil
}
