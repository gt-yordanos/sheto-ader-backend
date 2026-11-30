package customers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/shetoader/backend/internal/identity"
	"github.com/shetoader/backend/internal/platform/apierror"
)

func RegisterRoutes(router *gin.Engine, svc *Service, requireAuth gin.HandlerFunc) {
	group := router.Group("/v1/customers")
	if requireAuth != nil {
		group.Use(requireAuth)
	}
	group.GET("", func(c *gin.Context) {
		p, ok := identity.CurrentPrincipal(c)
		if !ok {
			apierror.Write(c, apierror.New(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
			return
		}
		items, err := svc.List(c.Request.Context(), p.BusinessID)
		if err != nil {
			apierror.Write(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"customers": items})
	})
	group.POST("", func(c *gin.Context) {
		p, ok := identity.CurrentPrincipal(c)
		if !ok {
			apierror.Write(c, apierror.New(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
			return
		}
		if !p.Can(identity.PermissionCustomerWrite) {
			apierror.Write(c, apierror.Forbidden("Insufficient role"))
			return
		}
		var req customerRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			apierror.Write(c, apierror.Validation("Invalid request body", nil))
			return
		}
		item, err := svc.Create(c.Request.Context(), p.BusinessID, req)
		if err != nil {
			apierror.Write(c, err)
			return
		}
		c.JSON(http.StatusCreated, item)
	})
	group.GET("/:id", func(c *gin.Context) {
		p, ok := identity.CurrentPrincipal(c)
		if !ok {
			apierror.Write(c, apierror.New(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
			return
		}
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			apierror.Write(c, apierror.Validation("Invalid customer id", nil))
			return
		}
		item, err := svc.Get(c.Request.Context(), p.BusinessID, id)
		if err != nil {
			apierror.Write(c, err)
			return
		}
		c.JSON(http.StatusOK, item)
	})
	group.PUT("/:id", func(c *gin.Context) {
		p, ok := identity.CurrentPrincipal(c)
		if !ok {
			apierror.Write(c, apierror.New(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
			return
		}
		if !p.Can(identity.PermissionCustomerWrite) {
			apierror.Write(c, apierror.Forbidden("Insufficient role"))
			return
		}
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			apierror.Write(c, apierror.Validation("Invalid customer id", nil))
			return
		}
		var req customerRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			apierror.Write(c, apierror.Validation("Invalid request body", nil))
			return
		}
		item, err := svc.Update(c.Request.Context(), p.BusinessID, id, req)
		if err != nil {
			apierror.Write(c, err)
			return
		}
		c.JSON(http.StatusOK, item)
	})
}
