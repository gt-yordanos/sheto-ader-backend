package verify

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/shetoader/backend/internal/identity"
	"github.com/shetoader/backend/internal/platform/apierror"
)

func apiErrorCode(err error) string {
	var domain *apierror.Error
	if errors.As(err, &domain) {
		return domain.Code
	}
	return ""
}

func verificationForOverride(outcome string, receiver string) Verification {
	return Verification{
		ID:            uuid.New(),
		BusinessID:    uuid.New(),
		Outcome:       outcome,
		ReceiverMatch: sql.NullString{String: receiver, Valid: receiver != ""},
	}
}

func TestReceiverNoneOverrideRejected(t *testing.T) {
	verification := verificationForOverride("receiver_mismatch", "none")
	err := validateOverride(verification, "weak_receiver", "manager approved")
	if apiErrorCode(err) != "VERIFICATION_OVERRIDE_FORBIDDEN" {
		t.Fatalf("error code = %q, want VERIFICATION_OVERRIDE_FORBIDDEN", apiErrorCode(err))
	}
	store := newFakeStore()
	store.byID[verification.ID] = verification
	svc := &Service{store: store}
	principal := identity.Principal{UserID: uuid.New(), BusinessID: verification.BusinessID, Role: "manager"}
	_, err = svc.Override(context.Background(), principal, verification.ID, OverrideRequest{Kind: "weak_receiver", Reason: "manager approved"})
	if apiErrorCode(err) != "VERIFICATION_OVERRIDE_FORBIDDEN" {
		t.Fatalf("override error code = %q", apiErrorCode(err))
	}
}

func TestStaleOverrideRequiresStrongAndReason(t *testing.T) {
	staleStrong := verificationForOverride("stale", "strong")
	if err := validateOverride(staleStrong, "stale", "checked with owner"); err != nil {
		t.Fatalf("valid stale override rejected: %v", err)
	}
	if code := apiErrorCode(validateOverride(staleStrong, "stale", "")); code != "VALIDATION_FAILED" {
		t.Fatalf("missing reason code = %q, want VALIDATION_FAILED", code)
	}
	staleWeak := verificationForOverride("stale", "weak")
	if code := apiErrorCode(validateOverride(staleWeak, "stale", "checked")); code != "VERIFICATION_OVERRIDE_FORBIDDEN" {
		t.Fatalf("weak stale code = %q, want VERIFICATION_OVERRIDE_FORBIDDEN", code)
	}
	weakWeak := verificationForOverride("receiver_weak", "weak")
	if err := validateOverride(weakWeak, "weak_receiver", "checked"); err != nil {
		t.Fatalf("valid weak override rejected: %v", err)
	}
	already := staleStrong
	already.OverrideKind = sql.NullString{String: "stale", Valid: true}
	if code := apiErrorCode(validateOverride(already, "stale", "checked")); code != "VERIFICATION_OVERRIDDEN" {
		t.Fatalf("duplicate override code = %q", code)
	}
}

func TestOverrideServiceAppliesValidOverride(t *testing.T) {
	verification := verificationForOverride("stale", "strong")
	store := newFakeStore()
	store.byID[verification.ID] = verification
	store.byClient[verification.ClientID] = verification
	svc := &Service{store: store}
	manager := identity.Principal{UserID: uuid.New(), BusinessID: verification.BusinessID, Role: "manager"}
	response, err := svc.Override(context.Background(), manager, verification.ID, OverrideRequest{Kind: "stale", Reason: "owner confirmed"})
	if err != nil {
		t.Fatalf("override: %v", err)
	}
	if response.Outcome != "verified" || response.OverrideKind != "stale" {
		t.Fatalf("response = %+v", response)
	}
	cashier := identity.Principal{UserID: uuid.New(), BusinessID: verification.BusinessID, Role: "cashier"}
	_, err = svc.Override(context.Background(), cashier, verification.ID, OverrideRequest{Kind: "stale", Reason: "again"})
	if apiErrorCode(err) != "VERIFICATION_OVERRIDE_FORBIDDEN" && apiErrorCode(err) != "VERIFICATION_OVERRIDDEN" {
		t.Fatalf("cashier override code = %q", apiErrorCode(err))
	}
}
