package identity

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *Service) Refresh(ctx context.Context, rawToken string) (TokenPair, error) {
	if rawToken == "" {
		return TokenPair{}, domainError(401, "INVALID_REFRESH_TOKEN", "Invalid refresh token", nil, nil)
	}
	record, err := s.store.RefreshByHash(ctx, HashRefreshToken(rawToken))
	if errors.Is(err, pgx.ErrNoRows) {
		return TokenPair{}, domainError(401, "INVALID_REFRESH_TOKEN", "Invalid refresh token", nil, err)
	}
	if err != nil {
		return TokenPair{}, err
	}
	if time.Now().After(record.ExpiresAt) {
		return TokenPair{}, domainError(401, "REFRESH_EXPIRED", "Refresh token expired", nil, nil)
	}
	if record.RevokedAt != nil {
		if err := s.store.RevokeFamily(ctx, record.FamilyID); err != nil {
			return TokenPair{}, err
		}
		return TokenPair{}, domainError(401, "REFRESH_REUSE_DETECTED", "Refresh token reuse detected", nil, nil)
	}
	if record.RotatedAt != nil {
		if s.cfg.ReuseGrace > 0 && time.Since(*record.RotatedAt) <= s.cfg.ReuseGrace {
			principal, err := s.principalFor(ctx, record.SubjectID, record.DeviceID)
			if err != nil {
				return TokenPair{}, err
			}
			accessToken, expiresAt, err := s.tokens.IssueAccess(principal)
			if err != nil {
				return TokenPair{}, err
			}
			return TokenPair{AccessToken: accessToken, TokenType: "Bearer", ExpiresIn: int(time.Until(expiresAt).Seconds())}, nil
		}
		if err := s.store.RevokeFamily(ctx, record.FamilyID); err != nil {
			return TokenPair{}, err
		}
		return TokenPair{}, domainError(401, "REFRESH_REUSE_DETECTED", "Refresh token reuse detected", nil, nil)
	}

	principal, err := s.principalFor(ctx, record.SubjectID, record.DeviceID)
	if err != nil {
		return TokenPair{}, err
	}
	accessToken, expiresAt, err := s.tokens.IssueAccess(principal)
	if err != nil {
		return TokenPair{}, err
	}
	nextRaw, nextHash, nextExpiresAt, err := s.tokens.NewRefresh()
	if err != nil {
		return TokenPair{}, err
	}
	nextID, err := uuid.NewV7()
	if err != nil {
		return TokenPair{}, err
	}
	txStore, tx, err := s.store.Begin(ctx)
	if err != nil {
		return TokenPair{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := txStore.RotateRefreshToken(ctx, record.ID, nextID); err != nil {
		return TokenPair{}, err
	}
	if err := txStore.SaveRefreshToken(ctx, nextID, record.SubjectID, record.DeviceID, record.FamilyID, nextHash, nextExpiresAt); err != nil {
		return TokenPair{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return TokenPair{}, err
	}
	return TokenPair{
		AccessToken:  accessToken,
		RefreshToken: nextRaw,
		TokenType:    "Bearer",
		ExpiresIn:    int(time.Until(expiresAt).Seconds()),
	}, nil
}

func (s *Service) Logout(ctx context.Context, rawToken string) error {
	if rawToken == "" {
		return nil
	}
	record, err := s.store.RefreshByHash(ctx, HashRefreshToken(rawToken))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.store.RevokeRefreshToken(ctx, record.ID)
}

func (s *Service) issuePair(ctx context.Context, store *Store, userID uuid.UUID, deviceID uuid.UUID) (TokenPair, Principal, error) {
	principal, err := s.principalForStore(ctx, store, userID, deviceID)
	if err != nil {
		return TokenPair{}, Principal{}, err
	}
	accessToken, expiresAt, err := s.tokens.IssueAccess(principal)
	if err != nil {
		return TokenPair{}, Principal{}, err
	}
	rawToken, hash, refreshExpiresAt, err := s.tokens.NewRefresh()
	if err != nil {
		return TokenPair{}, Principal{}, err
	}
	tokenID, err := uuid.NewV7()
	if err != nil {
		return TokenPair{}, Principal{}, err
	}
	familyID, err := uuid.NewV7()
	if err != nil {
		return TokenPair{}, Principal{}, err
	}
	if err := store.SaveRefreshToken(ctx, tokenID, userID, deviceID, familyID, hash, refreshExpiresAt); err != nil {
		return TokenPair{}, Principal{}, err
	}
	return TokenPair{
		AccessToken:  accessToken,
		RefreshToken: rawToken,
		TokenType:    "Bearer",
		ExpiresIn:    int(time.Until(expiresAt).Seconds()),
	}, principal, nil
}

func (s *Service) principalFor(ctx context.Context, userID uuid.UUID, deviceID uuid.UUID) (Principal, error) {
	return s.principalForStore(ctx, s.store, userID, deviceID)
}

func (s *Service) principalForStore(ctx context.Context, store *Store, userID uuid.UUID, deviceID uuid.UUID) (Principal, error) {
	businessID, role, err := store.DefaultMembership(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Principal{}, domainError(403, "NO_BUSINESS", "User has no active business", nil, ErrForbidden)
	}
	if err != nil {
		return Principal{}, err
	}
	return Principal{UserID: userID, BusinessID: businessID, DeviceID: deviceID, Role: role}, nil
}
