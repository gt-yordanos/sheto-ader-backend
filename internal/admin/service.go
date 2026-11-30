package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shetoader/backend/internal/identity"
	platformerrors "github.com/shetoader/backend/internal/platform/errors"
	"github.com/shetoader/backend/internal/platform/middleware"
)

var (
	ErrAdminNotFound = errors.New("admin not found")
	ErrInvalidToken  = errors.New("invalid admin token")
	ErrTokenReuse    = errors.New("admin refresh token reuse detected")
)

type Config struct {
	AccessTTL      time.Duration
	RefreshTTL     time.Duration
	ChallengeTTL   time.Duration
	StepUpTTL      time.Duration
	EncryptionKey  string
	AllowBootstrap bool
}

type Service struct {
	pool   *pgxpool.Pool
	tokens *tokenManager
	key    []byte
	cfg    Config
}

type TokenPair struct {
	AccessToken      string    `json:"access_token"`
	RefreshToken     string    `json:"refresh_token"`
	TokenType        string    `json:"token_type"`
	AdminID          uuid.UUID `json:"admin_id"`
	Role             string    `json:"role"`
	ExpiresAt        time.Time `json:"expires_at"`
	RefreshExpiresAt time.Time `json:"refresh_expires_at"`
}

type AdminRecord struct {
	ID          uuid.UUID `json:"id"`
	Phone       string    `json:"phone"`
	Name        string    `json:"name"`
	Role        string    `json:"role"`
	Status      string    `json:"status"`
	TOTPEnabled bool      `json:"totp_enabled"`
}

func NewService(pool *pgxpool.Pool, privatePEM string, publicPEM string, cfg Config) (*Service, error) {
	tokens, err := newTokenManager(privatePEM, publicPEM)
	if err != nil {
		return nil, err
	}
	if cfg.AccessTTL <= 0 {
		cfg.AccessTTL = 15 * time.Minute
	}
	if cfg.RefreshTTL <= 0 {
		cfg.RefreshTTL = 12 * time.Hour
	}
	if cfg.ChallengeTTL <= 0 {
		cfg.ChallengeTTL = 5 * time.Minute
	}
	if cfg.StepUpTTL <= 0 {
		cfg.StepUpTTL = 5 * time.Minute
	}
	return &Service{pool: pool, tokens: tokens, key: deriveAdminKey(cfg.EncryptionKey), cfg: cfg}, nil
}

func (s *Service) adminStatus(ctx context.Context, id uuid.UUID) (string, error) {
	var status string
	err := s.pool.QueryRow(ctx, `SELECT status FROM platform_admins WHERE id = $1`, id).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrAdminNotFound
	}
	return status, err
}

func (s *Service) adminByID(ctx context.Context, id uuid.UUID) (AdminRecord, error) {
	var admin AdminRecord
	err := s.pool.QueryRow(ctx, `
		SELECT id, phone, name, role, status, totp_enabled
		FROM platform_admins WHERE id = $1`, id).Scan(
		&admin.ID, &admin.Phone, &admin.Name, &admin.Role, &admin.Status, &admin.TOTPEnabled,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return AdminRecord{}, ErrAdminNotFound
	}
	return admin, err
}

func (s *Service) passwordHashByID(ctx context.Context, id uuid.UUID) (string, error) {
	var hash string
	err := s.pool.QueryRow(ctx, `SELECT password_hash FROM platform_admins WHERE id = $1`, id).Scan(&hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrAdminNotFound
	}
	return hash, err
}

func (s *Service) adminByPhone(ctx context.Context, phone string) (AdminRecord, string, error) {
	var admin AdminRecord
	var passwordHash string
	err := s.pool.QueryRow(ctx, `
		SELECT id, phone, name, role, status, totp_enabled, password_hash
		FROM platform_admins WHERE phone = $1`, phone).Scan(
		&admin.ID, &admin.Phone, &admin.Name, &admin.Role, &admin.Status, &admin.TOTPEnabled, &passwordHash,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return AdminRecord{}, "", ErrAdminNotFound
	}
	return admin, passwordHash, err
}

func (s *Service) createAdmin(ctx context.Context, phone string, name string, password string, role string) (AdminRecord, error) {
	if err := identity.ValidatePassword(password); err != nil {
		return AdminRecord{}, err
	}
	if role != "super_admin" && role != "finance" && role != "support" {
		return AdminRecord{}, fmt.Errorf("invalid admin role")
	}
	passwordHash, err := identity.HashPassword(password)
	if err != nil {
		return AdminRecord{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return AdminRecord{}, err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO platform_admins (id, phone, name, password_hash, role)
		VALUES ($1, $2, $3, $4, $5)`, id, phone, name, passwordHash, role)
	if err != nil {
		return AdminRecord{}, err
	}
	return s.adminByID(ctx, id)
}

func (s *Service) issueTokenPair(ctx context.Context, admin AdminRecord) (TokenPair, error) {
	access, expiresAt, err := s.tokens.issue(admin.ID, admin.Role, TokenAccess, s.cfg.AccessTTL)
	if err != nil {
		return TokenPair{}, err
	}
	refreshRaw, refreshHash, err := newRefreshToken()
	if err != nil {
		return TokenPair{}, err
	}
	tokenID, err := uuid.NewV7()
	if err != nil {
		return TokenPair{}, err
	}
	familyID, err := uuid.NewV7()
	if err != nil {
		return TokenPair{}, err
	}
	refreshExpiresAt := time.Now().UTC().Add(s.cfg.RefreshTTL)
	_, err = s.pool.Exec(ctx, `
		INSERT INTO refresh_tokens (id, subject_type, subject_id, family_id, token_hash, expires_at)
		VALUES ($1, 'admin', $2, $3, $4, $5)`, tokenID, admin.ID, familyID, refreshHash, refreshExpiresAt)
	if err != nil {
		return TokenPair{}, err
	}
	return TokenPair{
		AccessToken: access, RefreshToken: refreshRaw, TokenType: "Bearer",
		AdminID: admin.ID, Role: admin.Role, ExpiresAt: expiresAt, RefreshExpiresAt: refreshExpiresAt,
	}, nil
}

func (s *Service) Audit(ctx context.Context, c *gin.Context, principal Principal, action string, entity string, entityID string, before any, after any) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	var ip any
	if value := c.ClientIP(); value != "" {
		ip = value
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO audit_log (id, actor_type, actor_id, action, entity, entity_id, before, after, ip, device, at)
		VALUES ($1, 'admin', $2, $3, $4, $5, $6, $7, $8, $9, now())`,
		id, principal.ID, action, entity, entityID, jsonBytes(before), jsonBytes(after), ip, c.GetHeader("User-Agent"))
	return err
}

func (s *Service) securityEvent(ctx context.Context, adminID uuid.UUID, kind string, detail map[string]any) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO security_events (id, kind, detail, at)
		VALUES ($1, $2, $3, now())`, id, kind, jsonBytes(detail))
	return err
}

func jsonBytes(value any) []byte {
	if value == nil {
		return nil
	}
	data, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	return data
}

func bearerToken(header string) string {
	return strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
}

func writeAPIError(c *gin.Context, status int, code string, message string, details any) {
	platformerrors.Write(c.Writer, status, code, message, details, requestID(c))
}

func requestID(c *gin.Context) string {
	return middleware.GetRequestID(c)
}
