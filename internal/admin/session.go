package admin

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type Session struct {
	ID        uuid.UUID  `json:"id"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	RotatedAt *time.Time `json:"rotated_at"`
	RevokedAt *time.Time `json:"revoked_at"`
}

func (s *Service) refreshTokens(ctx context.Context, raw string) (TokenPair, error) {
	hash := hashRefreshToken(raw)
	var tokenID, subjectID, familyID uuid.UUID
	var expiresAt time.Time
	var rotatedAt, revokedAt *time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT id, subject_id, family_id, expires_at, rotated_at, revoked_at
		FROM refresh_tokens
		WHERE subject_type = 'admin' AND token_hash = $1`, hash).Scan(
		&tokenID, &subjectID, &familyID, &expiresAt, &rotatedAt, &revokedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return TokenPair{}, ErrInvalidToken
	}
	if err != nil {
		return TokenPair{}, err
	}
	if revokedAt != nil || rotatedAt != nil {
		if err := s.revokeFamily(ctx, familyID); err != nil {
			return TokenPair{}, err
		}
		return TokenPair{}, ErrTokenReuse
	}
	if time.Now().UTC().After(expiresAt) {
		return TokenPair{}, ErrInvalidToken
	}
	admin, err := s.adminByID(ctx, subjectID)
	if err != nil {
		return TokenPair{}, err
	}
	if admin.Status != "active" {
		return TokenPair{}, ErrInvalidToken
	}
	nextRaw, nextHash, err := newRefreshToken()
	if err != nil {
		return TokenPair{}, err
	}
	nextID, err := uuid.NewV7()
	if err != nil {
		return TokenPair{}, err
	}
	now := time.Now().UTC()
	nextExpiresAt := now.Add(s.cfg.RefreshTTL)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return TokenPair{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `
		UPDATE refresh_tokens
		SET rotated_at = $1, replaced_by = $2
		WHERE id = $3 AND rotated_at IS NULL AND revoked_at IS NULL`, now, nextID, tokenID)
	if err != nil {
		return TokenPair{}, err
	}
	if tag.RowsAffected() != 1 {
		return TokenPair{}, ErrTokenReuse
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO refresh_tokens (id, subject_type, subject_id, family_id, token_hash, expires_at)
		VALUES ($1, 'admin', $2, $3, $4, $5)`, nextID, subjectID, familyID, nextHash, nextExpiresAt)
	if err != nil {
		return TokenPair{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return TokenPair{}, err
	}
	access, accessExpiresAt, err := s.tokens.issue(admin.ID, admin.Role, TokenAccess, s.cfg.AccessTTL)
	if err != nil {
		return TokenPair{}, err
	}
	return TokenPair{
		AccessToken: access, RefreshToken: nextRaw, TokenType: "Bearer",
		AdminID: admin.ID, Role: admin.Role, ExpiresAt: accessExpiresAt, RefreshExpiresAt: nextExpiresAt,
	}, nil
}

func (s *Service) revokeFamily(ctx context.Context, familyID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE refresh_tokens
		SET revoked_at = now()
		WHERE family_id = $1 AND revoked_at IS NULL`, familyID)
	return err
}

func (s *Service) sessions(ctx context.Context, adminID uuid.UUID) ([]Session, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, created_at, expires_at, rotated_at, revoked_at
		FROM refresh_tokens
		WHERE subject_type = 'admin' AND subject_id = $1
		ORDER BY created_at DESC`, adminID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sessions := make([]Session, 0)
	for rows.Next() {
		var item Session
		if err := rows.Scan(&item.ID, &item.CreatedAt, &item.ExpiresAt, &item.RotatedAt, &item.RevokedAt); err != nil {
			return nil, err
		}
		sessions = append(sessions, item)
	}
	return sessions, rows.Err()
}

func (s *Service) revokeSession(ctx context.Context, adminID uuid.UUID, sessionID uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE refresh_tokens
		SET revoked_at = now()
		WHERE subject_type = 'admin' AND subject_id = $1 AND id = $2 AND revoked_at IS NULL`, adminID, sessionID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrInvalidToken
	}
	return nil
}
