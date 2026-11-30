package syncx

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Change struct {
	Seq        int64     `json:"seq"`
	BusinessID uuid.UUID `json:"business_id"`
	Entity     string    `json:"entity"`
	EntityID   uuid.UUID `json:"entity_id"`
	Op         string    `json:"op"`
	At         time.Time `json:"at"`
}

type Store struct {
	db *pgxpool.Pool
}

func NewStore(db *pgxpool.Pool) *Store {
	return &Store{db: db}
}

func (s *Store) Exists(ctx context.Context, businessID uuid.UUID, entity string, entityID uuid.UUID) (bool, error) {
	var exists bool
	err := s.db.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM change_log
			WHERE business_id = $1 AND entity = $2 AND entity_id = $3
		)
	`, businessID, entity, entityID).Scan(&exists)
	return exists, err
}

func (s *Store) Append(ctx context.Context, businessID uuid.UUID, entity string, entityID uuid.UUID, op string) (int64, error) {
	var seq int64
	err := s.db.QueryRow(ctx, `
		INSERT INTO change_log (business_id, entity, entity_id, op)
		VALUES ($1, $2, $3, $4)
		RETURNING seq
	`, businessID, entity, entityID, op).Scan(&seq)
	return seq, err
}

func (s *Store) Pull(ctx context.Context, businessID uuid.UUID, cursor int64, limit int) ([]Change, error) {
	rows, err := s.db.Query(ctx, `
		SELECT seq, business_id, entity, entity_id, op, at
		FROM change_log
		WHERE business_id = $1 AND seq > $2
		ORDER BY seq
		LIMIT $3
	`, businessID, cursor, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	changes := make([]Change, 0)
	for rows.Next() {
		var change Change
		if err := rows.Scan(&change.Seq, &change.BusinessID, &change.Entity, &change.EntityID, &change.Op, &change.At); err != nil {
			return nil, err
		}
		changes = append(changes, change)
	}
	return changes, rows.Err()
}
