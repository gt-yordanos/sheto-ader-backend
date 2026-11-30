package identity

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shetoader/backend/internal/platform/cache"
	"github.com/shetoader/backend/internal/platform/entitlement"
)

type DomainError struct {
	Code    string
	Message string
	Status  int
	Details any
	Cause   error
}

func (e *DomainError) Error() string {
	if e.Cause != nil {
		return e.Cause.Error()
	}
	return e.Message
}

func domainError(status int, code string, message string, details any, cause error) *DomainError {
	return &DomainError{Code: code, Message: message, Status: status, Details: details, Cause: cause}
}

var (
	ErrNotFound        = errors.New("not found")
	ErrForbidden       = errors.New("forbidden")
	ErrInvalidPhone    = errors.New("invalid phone")
	ErrInvalidPassword = errors.New("invalid password")
	ErrInvalidCode     = errors.New("invalid code")
)

type SMSSender interface {
	SendResetCode(ctx context.Context, phone string, code string) error
}

type LogSMSSender struct{}

func (LogSMSSender) SendResetCode(context.Context, string, string) error {
	return nil
}

type ServiceConfig struct {
	AccessTTL  time.Duration
	RefreshTTL time.Duration
	ReuseGrace time.Duration
	TrialDays  int
}

type roleKey struct {
	UserID     uuid.UUID
	BusinessID uuid.UUID
}

type Service struct {
	store       *Store
	tokens      *TokenManager
	sms         SMSSender
	cfg         ServiceConfig
	roles       *cache.TTL[roleKey, string]
	entitlement func(context.Context, uuid.UUID) (entitlement.Info, error)
}

func NewService(pool *pgxpool.Pool, cfg ServiceConfig, privatePEM string, publicPEM string, sms SMSSender) (*Service, error) {
	tokens, err := NewTokenManager(privatePEM, publicPEM, TokenConfig{
		AccessTTL:  cfg.AccessTTL,
		RefreshTTL: cfg.RefreshTTL,
		ReuseGrace: cfg.ReuseGrace,
		Issuer:     "sheto-ader",
	})
	if err != nil {
		return nil, err
	}
	if sms == nil {
		sms = LogSMSSender{}
	}
	return &Service{store: NewStore(pool), tokens: tokens, sms: sms, cfg: cfg, roles: cache.NewTTL[roleKey, string](30 * time.Second)}, nil
}

func (s *Service) SetEntitlementProvider(provider func(context.Context, uuid.UUID) (entitlement.Info, error)) {
	if s == nil {
		return
	}
	s.entitlement = provider
}

func (s *Service) entitlementInfo(ctx context.Context, businessID uuid.UUID) (entitlement.Info, error) {
	if s == nil || s.entitlement == nil {
		return entitlement.Info{State: entitlement.StateReadOnly}, nil
	}
	return s.entitlement(ctx, businessID)
}

func validBusinessType(value string) bool {
	switch value {
	case "shop", "hotel", "cafe", "restaurant", "other":
		return true
	default:
		return false
	}
}

func parseOrGenerateUUID(value string) (uuid.UUID, error) {
	if value == "" {
		return uuid.NewV7()
	}
	return uuid.Parse(value)
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func jsonBytes(value any) []byte {
	data, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	return data
}

func equalBytes(a []byte, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	var diff byte
	for i := range a {
		diff |= a[i] ^ b[i]
	}
	return diff == 0
}

func randomSixDigits() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}
