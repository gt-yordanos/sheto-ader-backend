package subscription

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/shetoader/backend/internal/identity"
	"github.com/shetoader/backend/internal/platform/apierror"
)

func RegisterRoutes(router gin.IRoutes, svc *Service, requireAuth gin.HandlerFunc, requirePermission func(string) gin.HandlerFunc) {
	if router == nil || svc == nil {
		return
	}
	auth := orNext(requireAuth)
	readPermission := orNext(nil)
	writePermission := orNext(nil)
	if requirePermission != nil {
		readPermission = orNext(requirePermission(identity.PermissionSubscriptionRead))
		writePermission = orNext(requirePermission(identity.PermissionSubscriptionWrite))
	}
	router.GET("/v1/plans", auth, readPermission, svc.listPlansHandler)
	router.POST("/v1/orders", auth, writePermission, svc.createOrderHandler)
	router.POST("/v1/orders/:id/payment", auth, writePermission, svc.attachPaymentHandler)
	router.GET("/v1/subscription", auth, readPermission, svc.getSubscriptionHandler)
	router.POST("/v1/subscription/downgrade", auth, writePermission, svc.downgradeHandler)
}

func orNext(handler gin.HandlerFunc) gin.HandlerFunc {
	if handler == nil {
		return func(c *gin.Context) { c.Next() }
	}
	return handler
}

func (s *Service) listPlansHandler(c *gin.Context) {
	if _, ok := identity.CurrentPrincipal(c); !ok {
		apierror.Write(c, apierror.New(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
		return
	}
	plans, err := s.ListPlans(c.Request.Context())
	if err != nil {
		apierror.Write(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"plans": plans})
}

func (s *Service) createOrderHandler(c *gin.Context) {
	principal, ok := identity.CurrentPrincipal(c)
	if !ok {
		apierror.Write(c, apierror.New(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
		return
	}
	var request CreateOrderRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		apierror.Write(c, apierror.Validation("Invalid request body", nil))
		return
	}
	order, err := s.CreateOrder(c.Request.Context(), principal, request)
	if err != nil {
		apierror.Write(c, err)
		return
	}
	c.JSON(http.StatusCreated, order)
}

func (s *Service) attachPaymentHandler(c *gin.Context) {
	principal, ok := identity.CurrentPrincipal(c)
	if !ok {
		apierror.Write(c, apierror.New(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
		return
	}
	orderID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		apierror.Write(c, apierror.Validation("Invalid order id", map[string]string{"field": "id"}))
		return
	}
	var request AttachPaymentRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		apierror.Write(c, apierror.Validation("Invalid request body", nil))
		return
	}
	result, err := s.AttachPayment(c.Request.Context(), principal, orderID, request)
	if err != nil {
		apierror.Write(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (s *Service) getSubscriptionHandler(c *gin.Context) {
	principal, ok := identity.CurrentPrincipal(c)
	if !ok {
		apierror.Write(c, apierror.New(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
		return
	}
	info, err := s.GetSubscription(c.Request.Context(), principal.BusinessID)
	if err != nil {
		apierror.Write(c, err)
		return
	}
	c.JSON(http.StatusOK, info)
}

func (s *Service) downgradeHandler(c *gin.Context) {
	principal, ok := identity.CurrentPrincipal(c)
	if !ok {
		apierror.Write(c, apierror.New(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
		return
	}
	var request DowngradeRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		apierror.Write(c, apierror.Validation("Invalid request body", nil))
		return
	}
	info, err := s.Downgrade(c.Request.Context(), principal.BusinessID, request.PlanCode)
	if err != nil {
		apierror.Write(c, err)
		return
	}
	c.JSON(http.StatusOK, info)
}
