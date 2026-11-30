package identity

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type dbtx interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

type Store struct {
	db   dbtx
	pool *pgxpool.Pool
}

type User struct {
	ID           uuid.UUID
	Phone        string
	PasswordHash string
	Name         string
	Status       string
}

type Membership struct {
	BusinessID   uuid.UUID `json:"business_id"`
	BusinessName string    `json:"business_name"`
	Role         string    `json:"role"`
	Status       string    `json:"status"`
}

type Device struct {
	ID         uuid.UUID
	Platform   string
	AppVersion string
	LastSeenAt *time.Time
	CreatedAt  time.Time
}

type RefreshRecord struct {
	ID         uuid.UUID
	SubjectID  uuid.UUID
	DeviceID   uuid.UUID
	FamilyID   uuid.UUID
	Hash       []byte
	ExpiresAt  time.Time
	RotatedAt  *time.Time
	ReplacedBy uuid.NullUUID
	RevokedAt  *time.Time
}

type OTPState struct {
	ID        uuid.UUID
	Hash      []byte
	Attempts  int
	ExpiresAt time.Time
	Consumed  bool
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{db: pool, pool: pool}
}

func (s *Store) Begin(ctx context.Context) (*Store, pgx.Tx, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, nil, err
	}
	return &Store{db: tx}, tx, nil
}
