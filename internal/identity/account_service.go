package identity

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *Service) RequestOTP(ctx context.Context, phoneInput string, purpose string) (string, error) {
	phone, err := NormalizePhone(phoneInput)
	if err != nil {
		return "", domainError(422, "INVALID_PHONE", "Invalid phone number", nil, err)
	}
	if purpose != "reset" {
		return "", domainError(422, "INVALID_PURPOSE", "Invalid OTP purpose", nil, nil)
	}
	if _, err := s.store.UserByPhone(ctx, phone); errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	code, err := randomSixDigits()
	if err != nil {
		return "", err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(code))
	if err := s.store.ReplaceOTP(ctx, id, phone, purpose, sum[:], time.Now().Add(10*time.Minute)); err != nil {
		return "", err
	}
	if err := s.sms.SendResetCode(ctx, phone, code); err != nil {
		return "", err
	}
	return code, nil
}

func (s *Service) ResetPassword(ctx context.Context, phoneInput string, code string, newPassword string) error {
	phone, err := NormalizePhone(phoneInput)
	if err != nil {
		return domainError(422, "INVALID_PHONE", "Invalid phone number", nil, err)
	}
	if err := ValidatePassword(newPassword); err != nil {
		return domainError(422, "WEAK_PASSWORD", "Password is too weak", nil, err)
	}
	state, err := s.store.OTPState(ctx, phone, "reset")
	if errors.Is(err, pgx.ErrNoRows) {
		return domainError(400, "INVALID_CODE", "Invalid or expired code", nil, ErrInvalidCode)
	}
	if err != nil {
		return err
	}
	if state.Consumed || time.Now().After(state.ExpiresAt) || state.Attempts >= 5 {
		return domainError(400, "INVALID_CODE", "Invalid or expired code", nil, ErrInvalidCode)
	}
	sum := sha256.Sum256([]byte(code))
	if !equalBytes(sum[:], state.Hash) {
		if err := s.store.IncrementOTPAttempt(ctx, state.ID); err != nil {
			return err
		}
		return domainError(400, "INVALID_CODE", "Invalid or expired code", nil, ErrInvalidCode)
	}
	user, err := s.store.UserByPhone(ctx, phone)
	if errors.Is(err, pgx.ErrNoRows) {
		return domainError(400, "INVALID_CODE", "Invalid or expired code", nil, ErrInvalidCode)
	}
	if err != nil {
		return err
	}
	passwordHash, err := HashPassword(newPassword)
	if err != nil {
		return err
	}
	txStore, tx, err := s.store.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := txStore.UpdatePassword(ctx, user.ID, passwordHash); err != nil {
		return err
	}
	if err := txStore.ConsumeOTP(ctx, state.ID); err != nil {
		return err
	}
	if err := txStore.RevokeUserTokens(ctx, user.ID); err != nil {
		return err
	}
	auditID, err := uuid.NewV7()
	if err != nil {
		return err
	}
	if err := txStore.AppendAudit(ctx, auditID, "user", user.ID, "password_reset", "user", user.ID.String(), nil, nil, "", ""); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Service) ChangePassword(ctx context.Context, userID uuid.UUID, oldPassword string, newPassword string) error {
	user, err := s.store.UserByID(ctx, userID)
	if err != nil {
		return err
	}
	if !VerifyPassword(user.PasswordHash, oldPassword) {
		return domainError(401, "INVALID_PASSWORD", "Current password is incorrect", nil, ErrInvalidPassword)
	}
	if err := ValidatePassword(newPassword); err != nil {
		return domainError(422, "WEAK_PASSWORD", "Password is too weak", nil, err)
	}
	passwordHash, err := HashPassword(newPassword)
	if err != nil {
		return err
	}
	txStore, tx, err := s.store.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := txStore.UpdatePassword(ctx, userID, passwordHash); err != nil {
		return err
	}
	if err := txStore.RevokeUserTokens(ctx, userID); err != nil {
		return err
	}
	auditID, err := uuid.NewV7()
	if err != nil {
		return err
	}
	if err := txStore.AppendAudit(ctx, auditID, "user", userID, "password_change", "user", userID.String(), nil, nil, "", ""); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Service) SwitchBusiness(ctx context.Context, userID uuid.UUID, businessID uuid.UUID, deviceID uuid.UUID) (TokenPair, Principal, error) {
	role, err := s.store.MembershipFor(ctx, userID, businessID)
	if errors.Is(err, pgx.ErrNoRows) {
		return TokenPair{}, Principal{}, domainError(404, "NOT_FOUND", "Business not found", nil, ErrNotFound)
	}
	if err != nil {
		return TokenPair{}, Principal{}, err
	}
	principal := Principal{UserID: userID, BusinessID: businessID, DeviceID: deviceID, Role: role}
	accessToken, expiresAt, err := s.tokens.IssueAccess(principal)
	if err != nil {
		return TokenPair{}, Principal{}, err
	}
	return TokenPair{AccessToken: accessToken, TokenType: "Bearer", ExpiresIn: int(time.Until(expiresAt).Seconds())}, principal, nil
}

func (s *Service) AddMember(ctx context.Context, actor Principal, phone string, role string) (UserView, error) {
	if !actor.Can(PermissionMembershipWrite) {
		return UserView{}, domainError(403, "FORBIDDEN", "Insufficient role", nil, ErrForbidden)
	}
	if role != "manager" && role != "cashier" {
		return UserView{}, domainError(422, "INVALID_ROLE", "Role must be manager or cashier", nil, nil)
	}
	normalized, err := NormalizePhone(phone)
	if err != nil {
		return UserView{}, domainError(422, "INVALID_PHONE", "Invalid phone number", nil, err)
	}
	user, err := s.store.UserByPhone(ctx, normalized)
	if errors.Is(err, pgx.ErrNoRows) {
		return UserView{}, domainError(404, "USER_NOT_FOUND", "User not found", nil, ErrNotFound)
	}
	if err != nil {
		return UserView{}, err
	}
	info, err := s.entitlementInfo(ctx, actor.BusinessID)
	if err != nil {
		return UserView{}, err
	}
	if info.MaxUsers != nil && info.SeatsUsed >= *info.MaxUsers {
		return UserView{}, domainError(http.StatusConflict, "SEAT_LIMIT_REACHED", "Seat limit reached", jsonBytes(map[string]any{
			"max_users":  *info.MaxUsers,
			"seats_used": info.SeatsUsed,
		}), nil)
	}
	txStore, tx, err := s.store.Begin(ctx)
	if err != nil {
		return UserView{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := txStore.CreateMember(ctx, actor.BusinessID, user.ID, role); err != nil {
		if isUniqueViolation(err) {
			return UserView{}, domainError(409, "MEMBER_EXISTS", "User is already a member", nil, err)
		}
		return UserView{}, err
	}
	auditID, err := uuid.NewV7()
	if err != nil {
		return UserView{}, err
	}
	if err := txStore.AppendAudit(ctx, auditID, "user", actor.UserID, "member_added", "business", actor.BusinessID.String(), nil,
		jsonBytes(map[string]any{"user_id": user.ID, "role": role}), "", ""); err != nil {
		return UserView{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return UserView{}, err
	}
	return UserView{ID: user.ID, Phone: user.Phone, Name: user.Name, Status: user.Status}, nil
}

func (s *Service) Profile(ctx context.Context, userID uuid.UUID) (UserView, []Membership, error) {
	user, err := s.store.UserByID(ctx, userID)
	if err != nil {
		return UserView{}, nil, err
	}
	memberships, err := s.store.ListMemberships(ctx, userID)
	if err != nil {
		return UserView{}, nil, err
	}
	return UserView{ID: user.ID, Phone: user.Phone, Name: user.Name, Status: user.Status}, memberships, nil
}

func (s *Service) Memberships(ctx context.Context, userID uuid.UUID) ([]Membership, error) {
	return s.store.ListMemberships(ctx, userID)
}

func (s *Service) Devices(ctx context.Context, userID uuid.UUID) ([]Device, error) {
	return s.store.ListDevices(ctx, userID)
}

func (s *Service) DeleteDevice(ctx context.Context, userID uuid.UUID, deviceID uuid.UUID) error {
	if err := s.store.DeleteDevice(ctx, userID, deviceID); err != nil {
		return err
	}
	auditID, err := uuid.NewV7()
	if err != nil {
		return err
	}
	return s.store.AppendAudit(ctx, auditID, "user", userID, "device_removed", "device", deviceID.String(), nil, nil, "", "")
}

func (s *Service) LogoutAll(ctx context.Context, userID uuid.UUID) error {
	return s.store.RevokeUserTokens(ctx, userID)
}
