package identity

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *Store) TrialDays(ctx context.Context) (int, error) {
	var days int
	err := s.db.QueryRow(ctx, `SELECT (value #>> '{}')::int FROM platform_settings WHERE key = 'trial_days'`).Scan(&days)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return days, err
}

func (s *Store) CreateUser(ctx context.Context, id uuid.UUID, phone string, passwordHash string, name string) error {
	_, err := s.db.Exec(ctx, `INSERT INTO users (id, phone, password_hash, name) VALUES ($1, $2, $3, $4)`, id, phone, passwordHash, name)
	return err
}

func (s *Store) CreateBusiness(ctx context.Context, id uuid.UUID, name string, businessType string) error {
	_, err := s.db.Exec(ctx, `INSERT INTO businesses (id, name, type) VALUES ($1, $2, $3)`, id, name, businessType)
	return err
}

func (s *Store) CreateBusinessSettings(ctx context.Context, businessID uuid.UUID) error {
	_, err := s.db.Exec(ctx, `INSERT INTO business_settings (business_id) VALUES ($1)`, businessID)
	return err
}

func (s *Store) CreateMembership(ctx context.Context, businessID uuid.UUID, userID uuid.UUID, role string) error {
	_, err := s.db.Exec(ctx, `INSERT INTO memberships (business_id, user_id, role) VALUES ($1, $2, $3)`, businessID, userID, role)
	return err
}

func (s *Store) CreateCashAccount(ctx context.Context, id uuid.UUID, businessID uuid.UUID) error {
	_, err := s.db.Exec(ctx, `INSERT INTO money_accounts (id, business_id, kind, label) VALUES ($1, $2, 'cash', 'Cash')`, id, businessID)
	return err
}

func (s *Store) CreateTrial(ctx context.Context, id uuid.UUID, businessID uuid.UUID, days int) error {
	if days <= 0 {
		return nil
	}
	_, err := s.db.Exec(ctx, `
		INSERT INTO subscriptions (id, business_id, plan_code, starts_at, ends_at, source)
		VALUES ($1, $2, 'starter', now(), now() + ($3 * interval '1 day'), 'trial')
	`, id, businessID, days)
	return err
}

func (s *Store) CreateDevice(ctx context.Context, id uuid.UUID, userID uuid.UUID, platform string, appVersion string) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO devices (id, user_id, platform, app_version, last_seen_at)
		VALUES ($1, $2, NULLIF($3, ''), NULLIF($4, ''), now())
		ON CONFLICT (id) DO UPDATE SET
		  platform = EXCLUDED.platform,
		  app_version = EXCLUDED.app_version,
		  last_seen_at = now()
	`, id, userID, platform, appVersion)
	return err
}

func (s *Store) UserByPhone(ctx context.Context, phone string) (User, error) {
	var user User
	err := s.db.QueryRow(ctx, `SELECT id, phone, password_hash, name, status FROM users WHERE phone = $1`, phone).
		Scan(&user.ID, &user.Phone, &user.PasswordHash, &user.Name, &user.Status)
	return user, err
}

func (s *Store) UserByID(ctx context.Context, id uuid.UUID) (User, error) {
	var user User
	err := s.db.QueryRow(ctx, `SELECT id, phone, password_hash, name, status FROM users WHERE id = $1`, id).
		Scan(&user.ID, &user.Phone, &user.PasswordHash, &user.Name, &user.Status)
	return user, err
}

func (s *Store) UpdatePassword(ctx context.Context, userID uuid.UUID, passwordHash string) error {
	_, err := s.db.Exec(ctx, `UPDATE users SET password_hash = $2 WHERE id = $1`, userID, passwordHash)
	return err
}

func (s *Store) MembershipFor(ctx context.Context, userID uuid.UUID, businessID uuid.UUID) (string, error) {
	var role string
	err := s.db.QueryRow(ctx, `SELECT role FROM memberships WHERE user_id = $1 AND business_id = $2 AND status = 'active'`, userID, businessID).Scan(&role)
	return role, err
}

func (s *Store) DefaultMembership(ctx context.Context, userID uuid.UUID) (uuid.UUID, string, error) {
	var businessID uuid.UUID
	var role string
	err := s.db.QueryRow(ctx, `
		SELECT business_id, role FROM memberships
		WHERE user_id = $1 AND status = 'active'
		ORDER BY CASE role WHEN 'owner' THEN 0 WHEN 'manager' THEN 1 ELSE 2 END, created_at
		LIMIT 1
	`, userID).Scan(&businessID, &role)
	return businessID, role, err
}

func (s *Store) ListMemberships(ctx context.Context, userID uuid.UUID) ([]Membership, error) {
	rows, err := s.db.Query(ctx, `
		SELECT m.business_id, b.name, m.role, m.status
		FROM memberships m JOIN businesses b ON b.id = m.business_id
		WHERE m.user_id = $1
		ORDER BY b.created_at
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	memberships := make([]Membership, 0)
	for rows.Next() {
		var membership Membership
		if err := rows.Scan(&membership.BusinessID, &membership.BusinessName, &membership.Role, &membership.Status); err != nil {
			return nil, err
		}
		memberships = append(memberships, membership)
	}
	return memberships, rows.Err()
}

func (s *Store) CreateMember(ctx context.Context, businessID uuid.UUID, userID uuid.UUID, role string) error {
	_, err := s.db.Exec(ctx, `INSERT INTO memberships (business_id, user_id, role) VALUES ($1, $2, $3)`, businessID, userID, role)
	return err
}

func (s *Store) ListDevices(ctx context.Context, userID uuid.UUID) ([]Device, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id, COALESCE(platform, ''), COALESCE(app_version, ''), last_seen_at, created_at
		FROM devices WHERE user_id = $1 ORDER BY created_at DESC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	devices := make([]Device, 0)
	for rows.Next() {
		var device Device
		if err := rows.Scan(&device.ID, &device.Platform, &device.AppVersion, &device.LastSeenAt, &device.CreatedAt); err != nil {
			return nil, err
		}
		devices = append(devices, device)
	}
	return devices, rows.Err()
}

func (s *Store) DeleteDevice(ctx context.Context, userID uuid.UUID, deviceID uuid.UUID) error {
	_, err := s.db.Exec(ctx, `DELETE FROM devices WHERE id = $1 AND user_id = $2`, deviceID, userID)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, `UPDATE refresh_tokens SET revoked_at = now() WHERE device_id = $1 AND revoked_at IS NULL`, deviceID)
	return err
}
