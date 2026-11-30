package entitlement

import (
	"context"
	"database/sql"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/shetoader/backend/internal/platform/cache"
)

type State string

const (
	StateActive   State = "active"
	StateGrace    State = "grace"
	StateReadOnly State = "read_only"

	Active   = StateActive
	Grace    = StateGrace
	ReadOnly = StateReadOnly
)

type Info struct {
	PlanCode  string     `json:"plan"`
	MaxUsers  *int       `json:"max_users"`
	EndsAt    *time.Time `json:"ends_at"`
	State     State      `json:"state"`
	SeatsUsed int        `json:"seats_used"`
}

type DB interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func Get(ctx context.Context, db DB, businessID uuid.UUID) (Info, error) {
	var planCode sql.NullString
	var endsAt sql.NullTime
	var maxUsers sql.NullInt64
	var seatsUsed int64
	var graceDays sql.NullInt64
	err := db.QueryRow(ctx, `
WITH latest AS (
  SELECT s.plan_code, s.ends_at, p.max_users
  FROM subscriptions s
  LEFT JOIN plans p ON p.code = s.plan_code
  WHERE s.business_id = $1
  ORDER BY s.ends_at DESC, s.created_at DESC, s.id DESC
  LIMIT 1
)
SELECT latest.plan_code,
       latest.ends_at,
       latest.max_users,
       (SELECT count(*) FROM memberships m WHERE m.business_id = $1 AND m.status = 'active'),
       (SELECT (ps.value #>> '{}')::bigint FROM platform_settings ps WHERE ps.key = 'grace_days')
FROM (SELECT 1) AS one
LEFT JOIN latest ON true`, businessID).
		Scan(&planCode, &endsAt, &maxUsers, &seatsUsed, &graceDays)
	if err != nil {
		return Info{}, err
	}
	info := Info{State: StateReadOnly, SeatsUsed: int(seatsUsed)}
	if planCode.Valid {
		info.PlanCode = planCode.String
	}
	if maxUsers.Valid {
		value := int(maxUsers.Int64)
		info.MaxUsers = &value
	}
	if endsAt.Valid {
		value := endsAt.Time.UTC()
		info.EndsAt = &value
	}
	if !endsAt.Valid {
		return info, nil
	}
	now := time.Now().UTC()
	if !now.After(*info.EndsAt) {
		info.State = StateActive
		return info, nil
	}
	days := 7
	if graceDays.Valid {
		days = int(graceDays.Int64)
	}
	if !now.After(info.EndsAt.AddDate(0, 0, days)) {
		info.State = StateGrace
	}
	return info, nil
}

type Cached struct {
	cache *cache.TTL[uuid.UUID, Info]
}

func NewCached(ttl time.Duration) *Cached {
	return &Cached{cache: cache.NewTTL[uuid.UUID, Info](ttl)}
}

func (c *Cached) Get(ctx context.Context, db DB, businessID uuid.UUID) (Info, error) {
	if c != nil {
		if info, ok := c.cache.Get(businessID); ok {
			return info, nil
		}
	}
	info, err := Get(ctx, db, businessID)
	if err != nil {
		return Info{}, err
	}
	if c != nil {
		c.cache.Set(businessID, info)
	}
	return info, nil
}

func (c *Cached) Invalidate(businessID uuid.UUID) {
	if c != nil {
		c.cache.Delete(businessID)
	}
}

func IsWrittenState(state State) bool {
	return state == StateActive || state == StateGrace
}

func IsWritable(state State) bool {
	return IsWrittenState(state)
}

func (i Info) IsWritable() bool {
	return IsWrittenState(i.State)
}
