package identity

import (
	"context"
	"time"

	"github.com/google/uuid"
)

func (s *Service) Register(ctx context.Context, input RegisterInput) (AuthResponse, error) {
	phone, err := NormalizePhone(input.Phone)
	if err != nil {
		return AuthResponse{}, domainError(422, "INVALID_PHONE", "Invalid phone number", nil, err)
	}
	if err := ValidatePassword(input.Password); err != nil {
		return AuthResponse{}, domainError(422, "WEAK_PASSWORD", "Password is too weak", nil, err)
	}
	if input.Name == "" || input.BusinessName == "" {
		return AuthResponse{}, domainError(422, "INVALID_REQUEST", "Name and business name are required", nil, nil)
	}
	if !validBusinessType(input.BusinessType) {
		return AuthResponse{}, domainError(422, "INVALID_BUSINESS_TYPE", "Invalid business type", nil, nil)
	}
	passwordHash, err := HashPassword(input.Password)
	if err != nil {
		return AuthResponse{}, err
	}

	userID, err := uuid.NewV7()
	if err != nil {
		return AuthResponse{}, err
	}
	businessID, err := uuid.NewV7()
	if err != nil {
		return AuthResponse{}, err
	}
	cashAccountID, err := uuid.NewV7()
	if err != nil {
		return AuthResponse{}, err
	}
	trialID, err := uuid.NewV7()
	if err != nil {
		return AuthResponse{}, err
	}
	deviceID, err := parseOrGenerateUUID(input.DeviceID)
	if err != nil {
		return AuthResponse{}, domainError(422, "INVALID_DEVICE_ID", "Invalid device id", nil, err)
	}
	auditID, err := uuid.NewV7()
	if err != nil {
		return AuthResponse{}, err
	}

	txStore, tx, err := s.store.Begin(ctx)
	if err != nil {
		return AuthResponse{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := txStore.CreateUser(ctx, userID, phone, passwordHash, input.Name); err != nil {
		if isUniqueViolation(err) {
			return AuthResponse{}, domainError(409, "PHONE_TAKEN", "Phone number is already registered", nil, err)
		}
		return AuthResponse{}, err
	}
	if err := txStore.CreateBusiness(ctx, businessID, input.BusinessName, input.BusinessType); err != nil {
		return AuthResponse{}, err
	}
	if err := txStore.CreateBusinessSettings(ctx, businessID); err != nil {
		return AuthResponse{}, err
	}
	if err := txStore.CreateMembership(ctx, businessID, userID, "owner"); err != nil {
		return AuthResponse{}, err
	}
	if err := txStore.CreateCashAccount(ctx, cashAccountID, businessID); err != nil {
		return AuthResponse{}, err
	}
	trialDays, err := txStore.TrialDays(ctx)
	if err != nil {
		return AuthResponse{}, err
	}
	if trialDays == 0 {
		trialDays = s.cfg.TrialDays
	}
	if err := txStore.CreateTrial(ctx, trialID, businessID, trialDays); err != nil {
		return AuthResponse{}, err
	}
	if err := txStore.CreateDevice(ctx, deviceID, userID, input.Platform, input.AppVersion); err != nil {
		return AuthResponse{}, err
	}
	if err := txStore.AppendAudit(ctx, auditID, "user", userID, "register", "business", businessID.String(), nil,
		jsonBytes(map[string]any{"business_id": businessID, "business_type": input.BusinessType}), input.IP, input.DeviceID); err != nil {
		return AuthResponse{}, err
	}
	tokens, principal, err := s.issuePair(ctx, txStore, userID, deviceID)
	if err != nil {
		return AuthResponse{}, err
	}
	memberships, err := txStore.ListMemberships(ctx, userID)
	if err != nil {
		return AuthResponse{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return AuthResponse{}, err
	}

	return AuthResponse{
		Tokens:     tokens,
		User:       UserView{ID: userID, Phone: phone, Name: input.Name, Status: "active"},
		BusinessID: principal.BusinessID,
		Role:       principal.Role,
		Businesses: memberships,
	}, nil
}

func (s *Service) Login(ctx context.Context, input LoginInput) (AuthResponse, error) {
	phone, err := NormalizePhone(input.Phone)
	if err != nil {
		return AuthResponse{}, domainError(422, "INVALID_PHONE", "Invalid phone number", nil, err)
	}
	_ = s.store.PruneLoginAttempts(ctx)

	failures, lastFailure, err := s.store.LoginAttemptState(ctx, phone)
	if err != nil {
		return AuthResponse{}, err
	}
	if failures >= 5 {
		backoff := time.Minute * time.Duration(1<<min(failures-5, 4))
		if backoff > 15*time.Minute {
			backoff = 15 * time.Minute
		}
		remaining := time.Until(lastFailure.Add(backoff))
		if remaining > 0 {
			seconds := int(remaining.Seconds()) + 1
			return AuthResponse{}, domainError(429, "LOGIN_LOCKED", "Too many failed login attempts", map[string]int{"retry_after": seconds}, nil)
		}
	}

	user, err := s.store.UserByPhone(ctx, phone)
	if err != nil || user.Status != "active" || !VerifyPassword(user.PasswordHash, input.Password) {
		_ = s.store.RecordLoginAttempt(ctx, phone, input.IP, false)
		return AuthResponse{}, domainError(401, "INVALID_CREDENTIALS", "Invalid phone or password", nil, ErrInvalidPassword)
	}
	if err := s.store.RecordLoginAttempt(ctx, phone, input.IP, true); err != nil {
		return AuthResponse{}, err
	}
	deviceID, err := parseOrGenerateUUID(input.DeviceID)
	if err != nil {
		return AuthResponse{}, domainError(422, "INVALID_DEVICE_ID", "Invalid device id", nil, err)
	}
	if err := s.store.CreateDevice(ctx, deviceID, user.ID, input.Platform, input.AppVersion); err != nil {
		return AuthResponse{}, err
	}
	tokens, principal, err := s.issuePair(ctx, s.store, user.ID, deviceID)
	if err != nil {
		return AuthResponse{}, err
	}
	memberships, err := s.store.ListMemberships(ctx, user.ID)
	if err != nil {
		return AuthResponse{}, err
	}
	return AuthResponse{
		Tokens:     tokens,
		User:       UserView{ID: user.ID, Phone: user.Phone, Name: user.Name, Status: user.Status},
		BusinessID: principal.BusinessID,
		Role:       principal.Role,
		Businesses: memberships,
	}, nil
}
