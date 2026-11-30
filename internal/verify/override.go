package verify

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/shetoader/backend/internal/identity"
	"github.com/shetoader/backend/internal/platform/apierror"
)

func (s *Service) Override(ctx context.Context, principal identity.Principal, id uuid.UUID, request OverrideRequest) (VerificationResponse, error) {
	if principal.Role != "" && !principal.Can(identity.PermissionVerifyOverride) {
		return VerificationResponse{}, apierror.New(http.StatusForbidden, "VERIFICATION_OVERRIDE_FORBIDDEN", "Manager permission required", nil, nil)
	}
	request.Kind = strings.TrimSpace(strings.ToLower(request.Kind))
	request.Reason = strings.TrimSpace(request.Reason)
	if request.Kind == "" || request.Reason == "" {
		return VerificationResponse{}, apierror.Validation("override kind and reason are required", nil)
	}
	verification, found, err := s.store.FindByID(ctx, principal.BusinessID, id)
	if err != nil {
		return VerificationResponse{}, err
	}
	if !found {
		return VerificationResponse{}, apierror.NotFound("Verification not found")
	}
	if err := validateOverride(verification, request.Kind, request.Reason); err != nil {
		return VerificationResponse{}, err
	}
	updated, err := s.store.UpdateOverride(ctx, id, request.Kind, request.Reason, principal.UserID, time.Now().UTC())
	if isNoRows(err) {
		return VerificationResponse{}, forbiddenOverride()
	}
	if err != nil {
		return VerificationResponse{}, err
	}
	return toResponse(updated), nil
}

func validateOverride(v Verification, kind string, reason string) error {
	if v.OverrideKind.Valid {
		return apierror.New(http.StatusConflict, "VERIFICATION_OVERRIDDEN", "Verification already overridden", nil, nil)
	}
	if reason == "" {
		return apierror.Validation("override reason is required", nil)
	}
	receiver := nullText(v.ReceiverMatch)
	switch {
	case v.Outcome == "receiver_weak" && receiver == "weak" && kind == "weak_receiver":
		return nil
	case v.Outcome == "stale" && receiver == "strong" && kind == "stale":
		return nil
	default:
		return forbiddenOverride()
	}
}

func forbiddenOverride() error {
	return apierror.New(http.StatusForbidden, "VERIFICATION_OVERRIDE_FORBIDDEN", "Override is not allowed for this verification", nil, nil)
}
