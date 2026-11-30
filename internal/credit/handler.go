package credit

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/shetoader/backend/internal/identity"
	"github.com/shetoader/backend/internal/platform/apierror"
)

func RegisterRoutes(router gin.IRoutes, svc *Service, requireAuth gin.HandlerFunc, requirePermission func(string) gin.HandlerFunc) {
	if router == nil || svc == nil {
		return
	}
	router.POST("/v1/credits", routeHandlers(svc.createHandler, requireAuth, permission(requirePermission, identity.PermissionCreditWrite))...)
	router.POST("/v1/credits/:id/payments", routeHandlers(svc.payHandler, requireAuth, permission(requirePermission, identity.PermissionCreditPayment))...)
	router.POST("/v1/credits/:id/reverse", routeHandlers(svc.reverseHandler, requireAuth, permission(requirePermission, identity.PermissionCreditReverse))...)
	router.GET("/v1/credits/:id/statement", routeHandlers(svc.statementHandler, requireAuth, permission(requirePermission, identity.PermissionCreditRead))...)
	router.GET("/v1/reports/credit-aging", routeHandlers(svc.agingHandler, requireAuth, permission(requirePermission, identity.PermissionCreditRead))...)
}

func routeHandlers(handler gin.HandlerFunc, middleware ...gin.HandlerFunc) []gin.HandlerFunc {
	handlers := make([]gin.HandlerFunc, 0, len(middleware)+1)
	for _, item := range middleware {
		if item != nil {
			handlers = append(handlers, item)
		}
	}
	return append(handlers, handler)
}

func permission(requirePermission func(string) gin.HandlerFunc, name string) gin.HandlerFunc {
	if requirePermission == nil {
		return nil
	}
	return requirePermission(name)
}

func (s *Service) createHandler(c *gin.Context) {
	principal, ok := identity.CurrentPrincipal(c)
	if !ok {
		apierror.Write(c, apierror.New(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
		return
	}
	if !principal.Can(identity.PermissionCreditWrite) {
		apierror.Write(c, apierror.Forbidden("Insufficient role"))
		return
	}
	var req CreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierror.Write(c, apierror.Validation("Invalid request body", nil))
		return
	}
	item, err := s.Create(c.Request.Context(), principal, req)
	if err != nil {
		apierror.Write(c, err)
		return
	}
	c.JSON(http.StatusCreated, item)
}

func (s *Service) payHandler(c *gin.Context) {
	principal, ok := identity.CurrentPrincipal(c)
	if !ok {
		apierror.Write(c, apierror.New(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
		return
	}
	if !principal.Can(identity.PermissionCreditPayment) {
		apierror.Write(c, apierror.Forbidden("Insufficient role"))
		return
	}
	creditID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		apierror.Write(c, apierror.Validation("Invalid credit id", nil))
		return
	}
	var req PayRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierror.Write(c, apierror.Validation("Invalid request body", nil))
		return
	}
	entry, err := s.Pay(c.Request.Context(), principal, creditID, req)
	if err != nil {
		apierror.Write(c, err)
		return
	}
	c.JSON(http.StatusOK, entry)
}

func (s *Service) reverseHandler(c *gin.Context) {
	principal, ok := identity.CurrentPrincipal(c)
	if !ok {
		apierror.Write(c, apierror.New(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
		return
	}
	if !principal.Can(identity.PermissionCreditReverse) {
		apierror.Write(c, apierror.Forbidden("Insufficient role"))
		return
	}
	creditID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		apierror.Write(c, apierror.Validation("Invalid credit id", nil))
		return
	}
	var req ReverseRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierror.Write(c, apierror.Validation("Invalid request body", nil))
		return
	}
	entry, err := s.Reverse(c.Request.Context(), principal, creditID, req)
	if err != nil {
		apierror.Write(c, err)
		return
	}
	c.JSON(http.StatusOK, entry)
}

func (s *Service) statementHandler(c *gin.Context) {
	principal, ok := identity.CurrentPrincipal(c)
	if !ok {
		apierror.Write(c, apierror.New(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
		return
	}
	if !principal.Can(identity.PermissionCreditRead) {
		apierror.Write(c, apierror.Forbidden("Insufficient role"))
		return
	}
	creditID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		apierror.Write(c, apierror.Validation("Invalid credit id", nil))
		return
	}
	statement, err := s.Statement(c.Request.Context(), principal.BusinessID, creditID)
	if err != nil {
		apierror.Write(c, err)
		return
	}
	c.JSON(http.StatusOK, statement)
}

func (s *Service) agingHandler(c *gin.Context) {
	principal, ok := identity.CurrentPrincipal(c)
	if !ok {
		apierror.Write(c, apierror.New(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
		return
	}
	if !principal.Can(identity.PermissionCreditRead) {
		apierror.Write(c, apierror.Forbidden("Insufficient role"))
		return
	}
	var asOf time.Time
	if raw := c.Query("as_of"); raw != "" {
		parsed, err := parseDate(raw)
		if err != nil {
			apierror.Write(c, apierror.Validation("Invalid as_of", nil))
			return
		}
		asOf = parsed
	}
	report, err := s.Aging(c.Request.Context(), principal.BusinessID, asOf)
	if err != nil {
		apierror.Write(c, err)
		return
	}
	c.JSON(http.StatusOK, report)
}
