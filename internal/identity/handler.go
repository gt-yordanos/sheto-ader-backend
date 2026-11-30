package identity

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	platformerrors "github.com/shetoader/backend/internal/platform/errors"
	"github.com/shetoader/backend/internal/platform/middleware"
)

func (s *Service) registerHandler(c *gin.Context) {
	var request registerRequest
	if err := decodeJSON(c, &request); err != nil {
		writeError(c, domainError(http.StatusBadRequest, "INVALID_JSON", "Invalid request body", nil, err))
		return
	}
	response, err := s.Register(c.Request.Context(), RegisterInput{
		Phone:        request.Phone,
		Password:     request.Password,
		Name:         request.Name,
		BusinessName: request.BusinessName,
		BusinessType: request.BusinessType,
		Platform:     request.Platform,
		AppVersion:   request.AppVersion,
		DeviceID:     request.DeviceID,
		IP:           c.ClientIP(),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, response)
}

func (s *Service) loginHandler(c *gin.Context) {
	var request loginRequest
	if err := decodeJSON(c, &request); err != nil {
		writeError(c, domainError(http.StatusBadRequest, "INVALID_JSON", "Invalid request body", nil, err))
		return
	}
	response, err := s.Login(c.Request.Context(), LoginInput{
		Phone:      request.Phone,
		Password:   request.Password,
		Platform:   request.Platform,
		AppVersion: request.AppVersion,
		DeviceID:   request.DeviceID,
		IP:         c.ClientIP(),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, response)
}

func (s *Service) refreshHandler(c *gin.Context) {
	var request refreshRequest
	if err := decodeJSON(c, &request); err != nil {
		writeError(c, domainError(http.StatusBadRequest, "INVALID_JSON", "Invalid request body", nil, err))
		return
	}
	tokens, err := s.Refresh(c.Request.Context(), request.RefreshToken)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, tokens)
}

func (s *Service) logoutHandler(c *gin.Context) {
	var request refreshRequest
	if err := decodeJSON(c, &request); err != nil {
		writeError(c, domainError(http.StatusBadRequest, "INVALID_JSON", "Invalid request body", nil, err))
		return
	}
	if err := s.Logout(c.Request.Context(), request.RefreshToken); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (s *Service) otpRequestHandler(c *gin.Context) {
	var request otpRequest
	if err := decodeJSON(c, &request); err != nil {
		writeError(c, domainError(http.StatusBadRequest, "INVALID_JSON", "Invalid request body", nil, err))
		return
	}
	if _, err := s.RequestOTP(c.Request.Context(), request.Phone, request.Purpose); err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"sent": true})
}

func (s *Service) passwordResetHandler(c *gin.Context) {
	var request passwordResetRequest
	if err := decodeJSON(c, &request); err != nil {
		writeError(c, domainError(http.StatusBadRequest, "INVALID_JSON", "Invalid request body", nil, err))
		return
	}
	if err := s.ResetPassword(c.Request.Context(), request.Phone, request.Code, request.NewPassword); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (s *Service) meHandler(c *gin.Context) {
	principal, _ := CurrentPrincipal(c)
	user, memberships, err := s.Profile(c.Request.Context(), principal.UserID)
	if err != nil {
		writeError(c, err)
		return
	}
	entitlementInfo, err := s.entitlementInfo(c.Request.Context(), principal.BusinessID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"user":        user,
		"businesses":  memberships,
		"business_id": principal.BusinessID,
		"role":        principal.Role,
		"plan":        entitlementInfo.PlanCode,
		"max_users":   entitlementInfo.MaxUsers,
		"ends_at":     entitlementInfo.EndsAt,
		"state":       entitlementInfo.State,
		"seats_used":  entitlementInfo.SeatsUsed,
	})
}

func (s *Service) passwordChangeHandler(c *gin.Context) {
	var request passwordChangeRequest
	if err := decodeJSON(c, &request); err != nil {
		writeError(c, domainError(http.StatusBadRequest, "INVALID_JSON", "Invalid request body", nil, err))
		return
	}
	principal, _ := CurrentPrincipal(c)
	if err := s.ChangePassword(c.Request.Context(), principal.UserID, request.OldPassword, request.NewPassword); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (s *Service) devicesHandler(c *gin.Context) {
	principal, _ := CurrentPrincipal(c)
	devices, err := s.Devices(c.Request.Context(), principal.UserID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"devices": devices})
}

func (s *Service) deleteDeviceHandler(c *gin.Context) {
	deviceID, err := uuid.Parse(c.Param("device_id"))
	if err != nil {
		writeError(c, domainError(http.StatusBadRequest, "INVALID_DEVICE_ID", "Invalid device id", nil, err))
		return
	}
	principal, _ := CurrentPrincipal(c)
	if err := s.DeleteDevice(c.Request.Context(), principal.UserID, deviceID); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (s *Service) switchBusinessHandler(c *gin.Context) {
	var request switchBusinessRequest
	if err := decodeJSON(c, &request); err != nil {
		writeError(c, domainError(http.StatusBadRequest, "INVALID_JSON", "Invalid request body", nil, err))
		return
	}
	businessID, err := uuid.Parse(request.BusinessID)
	if err != nil {
		writeError(c, domainError(http.StatusBadRequest, "INVALID_BUSINESS_ID", "Invalid business id", nil, err))
		return
	}
	principal, _ := CurrentPrincipal(c)
	tokens, switched, err := s.SwitchBusiness(c.Request.Context(), principal.UserID, businessID, principal.DeviceID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"tokens":      tokens,
		"business_id": switched.BusinessID,
		"role":        switched.Role,
	})
}

func (s *Service) addMemberHandler(c *gin.Context) {
	principal, _ := CurrentPrincipal(c)
	businessID, ok := parseBusinessIDParam(c)
	if !ok || businessID != principal.BusinessID {
		writeError(c, domainError(http.StatusNotFound, "NOT_FOUND", "Business not found", nil, ErrNotFound))
		return
	}
	var request addMemberRequest
	if err := decodeJSON(c, &request); err != nil {
		writeError(c, domainError(http.StatusBadRequest, "INVALID_JSON", "Invalid request body", nil, err))
		return
	}
	user, err := s.AddMember(c.Request.Context(), principal, request.Phone, request.Role)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, user)
}

func decodeJSON(c *gin.Context, target any) error {
	return json.NewDecoder(c.Request.Body).Decode(target)
}

func writeError(c *gin.Context, err error) {
	requestID := middleware.GetRequestID(c)
	var domain *DomainError
	if errors.As(err, &domain) {
		platformerrors.Write(c.Writer, domain.Status, domain.Code, domain.Message, domain.Details, requestID)
		return
	}
	platformerrors.Internal(c.Writer, requestID)
}
