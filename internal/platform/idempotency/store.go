package idempotency

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type State string

const (
	StateClaimed    State = "claimed"
	StateInProgress State = "in_progress"
	StateDone       State = "done"
	StateMismatch   State = "mismatch"
)

type Claim struct {
	State  State
	Status int
	Body   []byte
}

type Store struct {
	db *pgxpool.Pool
}

func NewStore(db *pgxpool.Pool) *Store {
	return &Store{db: db}
}

func HashRequest(body []byte) ([]byte, error) {
	canonical := bytes.TrimSpace(body)
	if len(canonical) > 0 && json.Valid(canonical) {
		var value any
		if err := json.Unmarshal(canonical, &value); err != nil {
			return nil, err
		}
		encoded, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		canonical = encoded
	}
	sum := sha256.Sum256(canonical)
	return sum[:], nil
}

func (s *Store) Claim(ctx context.Context, scopeID uuid.UUID, key string, endpoint string, requestHash []byte) (Claim, error) {
	var inserted bool
	err := s.db.QueryRow(ctx, `
		INSERT INTO idempotency_keys (scope_id, key, endpoint, request_hash, state)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (scope_id, key) DO NOTHING
		RETURNING true
	`, scopeID, key, endpoint, requestHash, StateInProgress).Scan(&inserted)
	if err == nil {
		return Claim{State: StateClaimed}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Claim{}, err
	}

	var state string
	var status sql.NullInt32
	var body []byte
	var storedHash []byte
	var storedEndpoint string
	err = s.db.QueryRow(ctx, `
		SELECT state, resp_status, resp_body, request_hash, endpoint
		FROM idempotency_keys WHERE scope_id = $1 AND key = $2
	`, scopeID, key).Scan(&state, &status, &body, &storedHash, &storedEndpoint)
	if err != nil {
		return Claim{}, err
	}
	if storedEndpoint != endpoint || !bytes.Equal(storedHash, requestHash) {
		return Claim{State: StateMismatch}, nil
	}
	if state == string(StateDone) {
		return Claim{State: StateDone, Status: int(status.Int32), Body: decodeStoredBody(body)}, nil
	}
	return Claim{State: StateInProgress}, nil
}

func (s *Store) Complete(ctx context.Context, scopeID uuid.UUID, key string, status int, body []byte) error {
	_, err := s.db.Exec(ctx, `
		UPDATE idempotency_keys SET state = $3, resp_status = $4, resp_body = $5
		WHERE scope_id = $1 AND key = $2
	`, scopeID, key, StateDone, status, jsonbBody(body))
	return err
}

func (s *Store) Delete(ctx context.Context, scopeID uuid.UUID, key string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM idempotency_keys WHERE scope_id = $1 AND key = $2`, scopeID, key)
	return err
}

func (s *Store) Purge(ctx context.Context, olderThan time.Duration) (int64, error) {
	tag, err := s.db.Exec(ctx, `DELETE FROM idempotency_keys WHERE created_at < now() - $1`, olderThan)
	return tag.RowsAffected(), err
}

func jsonbBody(body []byte) []byte {
	encoded, err := json.Marshal(string(body))
	if err != nil {
		return []byte("null")
	}
	return encoded
}

func decodeStoredBody(stored []byte) []byte {
	var body string
	if len(stored) == 0 || json.Unmarshal(stored, &body) != nil {
		return stored
	}
	return []byte(body)
}
