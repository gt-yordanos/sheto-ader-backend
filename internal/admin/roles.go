package admin

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/shetoader/backend/internal/platform/errors"
	"github.com/shetoader/backend/internal/platform/middleware"
)

const (
	PermDashboardRead     = "dashboard:read"
	PermBusinessRead      = "businesses:read"
	PermBusinessWrite     = "businesses:write"
	PermSubscriptionRead  = "subscriptions:read"
	PermSubscriptionWrite = "subscriptions:write"
	PermPaymentRead       = "payments:read"
	PermPaymentWrite      = "payments:write"
	PermPriceRead         = "prices:read"
	PermPriceWrite        = "prices:write"
	PermProviderRead      = "providers:read"
	PermProviderWrite     = "providers:write"
	PermSecretWrite       = "secrets:write"
	PermSecurityRead      = "security:read"
	PermAuditRead         = "audit:read"
	PermOpsRead           = "ops:read"
	PermOpsWrite          = "ops:write"
	PermSupportRead       = "support:read"
)

var rolePermissions = map[string]map[string]bool{
	"super_admin": allPermissions(),
	"finance": {
		PermDashboardRead: true, PermBusinessRead: true, PermSubscriptionRead: true,
		PermPaymentRead: true, PermPaymentWrite: true, PermPriceRead: true,
		PermPriceWrite: true, PermProviderRead: true, PermAuditRead: true,
		PermSupportRead: true,
	},
	"support": {
		PermDashboardRead: true, PermBusinessRead: true, PermSubscriptionRead: true,
		PermPaymentRead: true, PermPriceRead: true, PermProviderRead: true,
		PermSecurityRead: true, PermSupportRead: true,
	},
}

func allPermissions() map[string]bool {
	return map[string]bool{
		PermDashboardRead: true, PermBusinessRead: true, PermBusinessWrite: true,
		PermSubscriptionRead: true, PermSubscriptionWrite: true,
		PermPaymentRead: true, PermPaymentWrite: true, PermPriceRead: true,
		PermPriceWrite: true, PermProviderRead: true, PermProviderWrite: true,
		PermSecretWrite: true, PermSecurityRead: true, PermAuditRead: true,
		PermOpsRead: true, PermOpsWrite: true, PermSupportRead: true,
	}
}

func hasPermission(role string, permission string) bool {
	return rolePermissions[role][permission]
}

func CurrentAdmin(c *gin.Context) (Principal, bool) {
	value, ok := c.Get("admin_principal")
	if !ok {
		return Principal{}, false
	}
	principal, ok := value.(Principal)
	return principal, ok
}

func (s *Service) RequireAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		raw := strings.TrimSpace(strings.TrimPrefix(c.GetHeader("Authorization"), "Bearer "))
		principal, err := s.tokens.parse(raw, TokenAccess)
		if err != nil {
			errors.Write(c.Writer, http.StatusUnauthorized, "ADMIN_UNAUTHORIZED", "Admin authentication required", nil, middleware.GetRequestID(c))
			c.Abort()
			return
		}
		status, err := s.adminStatus(c.Request.Context(), principal.ID)
		if err != nil || status != "active" {
			errors.Write(c.Writer, http.StatusUnauthorized, "ADMIN_UNAUTHORIZED", "Admin account is inactive", nil, middleware.GetRequestID(c))
			c.Abort()
			return
		}
		c.Set("admin_principal", principal)
		c.Next()
	}
}

func RequirePermission(permission string) gin.HandlerFunc {
	return func(c *gin.Context) {
		principal, ok := CurrentAdmin(c)
		if !ok || !hasPermission(principal.Role, permission) {
			errors.Write(c.Writer, http.StatusForbidden, "ADMIN_FORBIDDEN", "Admin permission denied", map[string]any{"permission": permission}, middleware.GetRequestID(c))
			c.Abort()
			return
		}
		c.Next()
	}
}

func (s *Service) RequireStepUp() gin.HandlerFunc {
	return func(c *gin.Context) {
		principal, ok := CurrentAdmin(c)
		if !ok {
			errors.Write(c.Writer, http.StatusUnauthorized, "ADMIN_UNAUTHORIZED", "Admin authentication required", nil, middleware.GetRequestID(c))
			c.Abort()
			return
		}
		raw := strings.TrimSpace(c.GetHeader("X-Step-Up-Token"))
		stepPrincipal, err := s.tokens.parse(raw, TokenStepUp)
		if err != nil || stepPrincipal.ID != principal.ID {
			errors.Write(c.Writer, http.StatusForbidden, "STEP_UP_REQUIRED", "Step-up authentication required", nil, middleware.GetRequestID(c))
			c.Abort()
			return
		}
		c.Next()
	}
}
