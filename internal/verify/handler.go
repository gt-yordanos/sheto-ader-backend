package verify

import (
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/shetoader/backend/internal/identity"
	"github.com/shetoader/backend/internal/platform/apierror"
)

func RegisterRoutes(router *gin.Engine, svc *Service, requireAuth gin.HandlerFunc, requireOverride gin.HandlerFunc) {
	if router == nil || svc == nil {
		return
	}
	group := router.Group("/v1/verifications")
	if requireAuth != nil {
		group.Use(requireAuth)
	}
	group.POST("", svc.createHandler)
	group.GET("/:id", svc.getHandler)
	overrideGroup := group.Group("/:id")
	if requireOverride != nil {
		overrideGroup.Use(requireOverride)
	}
	overrideGroup.POST("/override", svc.overrideHandler)
}

func (s *Service) createHandler(c *gin.Context) {
	principal, ok := identity.CurrentPrincipal(c)
	if !ok {
		apierror.Write(c, apierror.New(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
		return
	}
	if principal.Role != "" && !principal.Can(identity.PermissionVerifyScan) {
		apierror.Write(c, apierror.Forbidden("Insufficient role"))
		return
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20+1))
	if err != nil || len(body) > 1<<20 {
		apierror.Write(c, apierror.Validation("request body too large", nil))
		return
	}
	var request CreateVerificationRequest
	if err := json.Unmarshal(body, &request); err != nil {
		apierror.Write(c, apierror.New(http.StatusBadRequest, "INVALID_JSON", "Invalid request body", nil, nil))
		return
	}
	hash := requestFingerprint(body)
	response, err := s.Create(c.Request.Context(), principal, request, hash)
	if err != nil {
		apierror.Write(c, err)
		return
	}
	c.JSON(response.HTTPStatus, response)
}

func (s *Service) getHandler(c *gin.Context) {
	principal, ok := identity.CurrentPrincipal(c)
	if !ok {
		apierror.Write(c, apierror.New(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		apierror.Write(c, apierror.Validation("invalid verification id", map[string]string{"field": "id"}))
		return
	}
	response, err := s.Get(c.Request.Context(), principal.BusinessID, id)
	if err != nil {
		apierror.Write(c, err)
		return
	}
	c.JSON(response.HTTPStatus, response)
}

func (s *Service) overrideHandler(c *gin.Context) {
	principal, ok := identity.CurrentPrincipal(c)
	if !ok {
		apierror.Write(c, apierror.New(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		apierror.Write(c, apierror.Validation("invalid verification id", map[string]string{"field": "id"}))
		return
	}
	var request OverrideRequest
	if err := json.NewDecoder(c.Request.Body).Decode(&request); err != nil {
		apierror.Write(c, apierror.New(http.StatusBadRequest, "INVALID_JSON", "Invalid request body", nil, nil))
		return
	}
	response, err := s.Override(c.Request.Context(), principal, id, request)
	if err != nil {
		apierror.Write(c, err)
		return
	}
	c.JSON(http.StatusOK, response)
}

func requestFingerprint(body []byte) []byte {
	hash := sha256.Sum256(body)
	return hash[:]
}
