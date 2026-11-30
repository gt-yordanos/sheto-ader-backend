package identity

import (
	"context"
	"time"

	"github.com/google/uuid"
)

func (s *Store) SaveRefreshToken(ctx context.Context, id uuid.UUID, userID uuid.UUID, deviceID uuid.UUID, familyID uuid.UUID, hash []byte, expiresAt time.Time) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO refresh_tokens (id, subject_type, subject_id, device_id, family_id, token_hash, expires_at)
		VALUES ($1, 'user', $2, $3, $4, $5, $6)
	`, id, userID, deviceID, familyID, hash, expiresAt)
	return err
}

func (s *Store) RefreshByHash(ctx context.Context, hash []byte) (RefreshRecord, error) {
	var record RefreshRecord
	err := s.db.QueryRow(ctx, `
		SELECT id, subject_id, device_id, family_id, token_hash, expires_at, rotated_at, replaced_by, revoked_at
		FROM refresh_tokens WHERE token_hash = $1
	`, hash).Scan(
		&record.ID,
		&record.SubjectID,
		&record.DeviceID,
		&record.FamilyID,
		&record.Hash,
		&record.ExpiresAt,
		&record.RotatedAt,
		&record.ReplacedBy,
		&record.RevokedAt,
	)
	return record, err
}

func (s *Store) RotateRefreshToken(ctx context.Context, oldID uuid.UUID, replacedBy uuid.UUID) error {
	_, err := s.db.Exec(ctx, `UPDATE refresh_tokens SET rotated_at = now(), replaced_by = $2 WHERE id = $1`, oldID, replacedBy)
	return err
}

func (s *Store) RevokeRefreshToken(ctx context.Context, id uuid.UUID) error {
	_, err := s.db.Exec(ctx, `UPDATE refresh_tokens SET revoked_at = now() WHERE id = $1`, id)
	return err
}

func (s *Store) RevokeFamily(ctx context.Context, familyID uuid.UUID) error {
	_, err := s.db.Exec(ctx, `UPDATE refresh_tokens SET revoked_at = now() WHERE family_id = $1 AND revoked_at IS NULL`, familyID)
	return err
}

func (s *Store) RevokeUserTokens(ctx context.Context, userID uuid.UUID) error {
	_, err := s.db.Exec(ctx, `UPDATE refresh_tokens SET revoked_at = now() WHERE subject_id = $1 AND revoked_at IS NULL`, userID)
	return err
}

func (s *Store) RecordLoginAttempt(ctx context.Context, phone string, ip string, ok bool) error {
	var ipValue any
	if ip != "" {
		ipValue = ip
	}
	_, err := s.db.Exec(ctx, `INSERT INTO login_attempts (phone, ip, ok) VALUES ($1, $2::inet, $3)`, phone, ipValue, ok)
	return err
}

func (s *Store) LoginAttemptState(ctx context.Context, phone string) (int, time.Time, error) {
	var failures int
	var lastFailure time.Time
	err := s.db.QueryRow(ctx, `
		WITH streak AS (
			SELECT ok, at FROM login_attempts
			WHERE phone = $1 AND at > COALESCE(
				(SELECT max(at) FROM login_attempts WHERE phone = $1 AND ok),
				now() - interval '24 hours'
			)
		)
		SELECT count(*) FILTER (WHERE NOT ok)::int,
		       COALESCE(max(at) FILTER (WHERE NOT ok), to_timestamp(0))
		FROM streak
	`, phone).Scan(&failures, &lastFailure)
	return failures, lastFailure, err
}

func (s *Store) PruneLoginAttempts(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `DELETE FROM login_attempts WHERE at < now() - interval '24 hours'`)
	return err
}

func (s *Store) ReplaceOTP(ctx context.Context, id uuid.UUID, phone string, purpose string, hash []byte, expiresAt time.Time) error {
	if _, err := s.db.Exec(ctx, `DELETE FROM otp_codes WHERE phone = $1 AND purpose = $2`, phone, purpose); err != nil {
		return err
	}
	_, err := s.db.Exec(ctx, `
		INSERT INTO otp_codes (id, phone, purpose, code_hash, expires_at)
		VALUES ($1, $2, $3, $4, $5)
	`, id, phone, purpose, hash, expiresAt)
	return err
}

func (s *Store) OTPState(ctx context.Context, phone string, purpose string) (OTPState, error) {
	var state OTPState
	err := s.db.QueryRow(ctx, `
		SELECT id, code_hash, attempts, expires_at, consumed_at IS NOT NULL
		FROM otp_codes WHERE phone = $1 AND purpose = $2
		ORDER BY created_at DESC LIMIT 1
	`, phone, purpose).Scan(&state.ID, &state.Hash, &state.Attempts, &state.ExpiresAt, &state.Consumed)
	return state, err
}

func (s *Store) IncrementOTPAttempt(ctx context.Context, id uuid.UUID) error {
	_, err := s.db.Exec(ctx, `UPDATE otp_codes SET attempts = attempts + 1 WHERE id = $1`, id)
	return err
}

func (s *Store) ConsumeOTP(ctx context.Context, id uuid.UUID) error {
	_, err := s.db.Exec(ctx, `UPDATE otp_codes SET consumed_at = now() WHERE id = $1`, id)
	return err
}

func (s *Store) AppendAudit(ctx context.Context, id uuid.UUID, actorType string, actorID uuid.UUID, action string, entity string, entityID string, before []byte, after []byte, ip string, device string) error {
	var ipValue any
	if ip != "" {
		ipValue = ip
	}
	_, err := s.db.Exec(ctx, `
		INSERT INTO audit_log (id, actor_type, actor_id, action, entity, entity_id, before, after, ip, device)
		VALUES ($1, $2, $3, $4, NULLIF($5, ''), NULLIF($6, ''), $7, $8, $9::inet, NULLIF($10, ''))
	`, id, actorType, actorID, action, entity, entityID, before, after, ipValue, device)
	return err
}
