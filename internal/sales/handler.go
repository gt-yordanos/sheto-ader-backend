package sales

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/shetoader/backend/internal/identity"
	"github.com/shetoader/backend/internal/platform/apierror"
)

func RegisterRoutes(router *gin.Engine, svc *Service, requireAuth gin.HandlerFunc) {
	group := router.Group("/v1/sales")
	if requireAuth != nil {
		group.Use(requireAuth)
	}
	group.POST("", func(c *gin.Context) {
		p, ok := identity.CurrentPrincipal(c)
		if !ok {
			apierror.Write(c, apierror.New(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
			return
		}
		if !p.Can(identity.PermissionSaleWrite) {
			apierror.Write(c, apierror.Forbidden("Insufficient role"))
			return
		}
		var req CreateSaleRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			apierror.Write(c, apierror.Validation("Invalid request body", nil))
			return
		}
		res, err := svc.CreateSale(c.Request.Context(), p, req)
		if err != nil {
			apierror.Write(c, err)
			return
		}
		status := http.StatusCreated
		if res.Replay {
			status = http.StatusOK
		}
		c.JSON(status, res.Sale)
	})
	group.GET("", func(c *gin.Context) {
		p, ok := identity.CurrentPrincipal(c)
		if !ok {
			apierror.Write(c, apierror.New(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
			return
		}
		limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
		res, err := svc.ListSales(c.Request.Context(), p.BusinessID, limit, c.Query("cursor"))
		if err != nil {
			apierror.Write(c, err)
			return
		}
		c.JSON(http.StatusOK, res)
	})
	group.GET("/:id", func(c *gin.Context) {
		p, ok := identity.CurrentPrincipal(c)
		if !ok {
			apierror.Write(c, apierror.New(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
			return
		}
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			apierror.Write(c, apierror.Validation("Invalid sale id", nil))
			return
		}
		sale, err := svc.GetSale(c.Request.Context(), p.BusinessID, id)
		if err != nil {
			apierror.Write(c, err)
			return
		}
		c.JSON(http.StatusOK, sale)
	})
	group.POST("/:id/void", func(c *gin.Context) {
		p, ok := identity.CurrentPrincipal(c)
		if !ok {
			apierror.Write(c, apierror.New(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
			return
		}
		if !p.Can(identity.PermissionSaleVoid) {
			apierror.Write(c, apierror.Forbidden("Insufficient role"))
			return
		}
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			apierror.Write(c, apierror.Validation("Invalid sale id", nil))
			return
		}
		var req VoidSaleRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			apierror.Write(c, apierror.Validation("Invalid request body", nil))
			return
		}
		sale, err := svc.VoidSale(c.Request.Context(), p, id, req)
		if err != nil {
			apierror.Write(c, err)
			return
		}
		c.JSON(http.StatusOK, sale)
	})
	_ = time.Now
}
