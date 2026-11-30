package identity

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platformerrors "github.com/shetoader/backend/internal/platform/errors"
	"github.com/shetoader/backend/internal/platform/middleware"
)

const (
	contextPrincipalKey = "identity_principal"

	PermissionMembershipWrite   = "membership:write"
	PermissionDeviceRead        = "device:read"
	PermissionDeviceDelete      = "device:delete"
	PermissionAccountWrite      = "account:write"
	PermissionCustomerWrite     = "customer:write"
	PermissionSaleWrite         = "sale:write"
	PermissionSaleVoid          = "sale:void"
	PermissionLateEntry         = "sale:late_entry"
	PermissionReportRead        = "report:read"
	PermissionDayClose          = "day:close"
	PermissionDayReopen         = "day:reopen"
	PermissionVerifyScan        = "verify:scan"
	PermissionVerifyOverride    = "verify:override"
	PermissionCreditWrite       = "credit:write"
	PermissionCreditPayment     = "credit:payment"
	PermissionCreditReverse     = "credit:reverse"
	PermissionCreditRead        = "credit:read"
	PermissionSubscriptionWrite = "subscription:write"
	PermissionSubscriptionRead  = "subscription:read"
)

var rolePermissions = map[string]map[string]bool{
	"owner": {
		PermissionMembershipWrite:   true,
		PermissionDeviceRead:        true,
		PermissionDeviceDelete:      true,
		PermissionAccountWrite:      true,
		PermissionCustomerWrite:     true,
		PermissionSaleWrite:         true,
		PermissionSaleVoid:          true,
		PermissionLateEntry:         true,
		PermissionReportRead:        true,
		PermissionDayClose:          true,
		PermissionDayReopen:         true,
		PermissionVerifyScan:        true,
		PermissionVerifyOverride:    true,
		PermissionCreditWrite:       true,
		PermissionCreditPayment:     true,
		PermissionCreditReverse:     true,
		PermissionCreditRead:        true,
		PermissionSubscriptionWrite: true,
		PermissionSubscriptionRead:  true,
	},
	"manager": {
		PermissionMembershipWrite:  true,
		PermissionDeviceRead:       true,
		PermissionDeviceDelete:     true,
		PermissionCustomerWrite:    true,
		PermissionSaleWrite:        true,
		PermissionSaleVoid:         true,
		PermissionLateEntry:        true,
		PermissionReportRead:       true,
		PermissionDayClose:         true,
		PermissionDayReopen:        true,
		PermissionVerifyScan:       true,
		PermissionVerifyOverride:   true,
		PermissionCreditWrite:      true,
		PermissionCreditPayment:    true,
		PermissionCreditReverse:    true,
		PermissionCreditRead:       true,
		PermissionSubscriptionRead: true,
	},
	"cashier": {
		PermissionDeviceRead:       true,
		PermissionDeviceDelete:     true,
		PermissionCustomerWrite:    true,
		PermissionSaleWrite:        true,
		PermissionVerifyScan:       true,
		PermissionCreditPayment:    true,
		PermissionCreditRead:       true,
		PermissionSubscriptionRead: true,
	},
}

func (p Principal) Can(permission string) bool {
	return rolePermissions[p.Role][permission]
}

func (s *Service) RequireAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		if !strings.HasPrefix(header, "Bearer ") {
			writeError(c, domainError(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
			c.Abort()
			return
		}
		principal, err := s.tokens.ParseAccess(strings.TrimPrefix(header, "Bearer "))
		if err != nil {
			writeError(c, domainError(http.StatusUnauthorized, "INVALID_TOKEN", "Invalid access token", nil, err))
			c.Abort()
			return
		}
		key := roleKey{UserID: principal.UserID, BusinessID: principal.BusinessID}
		var role string
		if s.roles != nil {
			role, _ = s.roles.Get(key)
		}
		if role == "" {
			var err error
			role, err = s.store.MembershipFor(c.Request.Context(), principal.UserID, principal.BusinessID)
			if errors.Is(err, pgx.ErrNoRows) {
				writeError(c, domainError(http.StatusNotFound, "NOT_FOUND", "Business not found", nil, ErrNotFound))
				c.Abort()
				return
			}
			if err != nil {
				platformerrors.Internal(c.Writer, middleware.GetRequestID(c))
				c.Abort()
				return
			}
			if s.roles != nil {
				s.roles.Set(key, role)
			}
		}
		principal.Role = role
		c.Set(contextPrincipalKey, principal)
		c.Next()
	}
}

func (s *Service) RequirePermission(permission string) gin.HandlerFunc {
	return func(c *gin.Context) {
		principal, ok := CurrentPrincipal(c)
		if !ok || !principal.Can(permission) {
			writeError(c, domainError(http.StatusForbidden, "FORBIDDEN", "Insufficient role", nil, ErrForbidden))
			c.Abort()
			return
		}
		c.Next()
	}
}

func CurrentPrincipal(c *gin.Context) (Principal, bool) {
	value, exists := c.Get(contextPrincipalKey)
	if !exists {
		return Principal{}, false
	}
	principal, ok := value.(Principal)
	return principal, ok
}

func parseBusinessIDParam(c *gin.Context) (uuid.UUID, bool) {
	businessID, err := uuid.Parse(c.Param("business_id"))
	return businessID, err == nil
}
