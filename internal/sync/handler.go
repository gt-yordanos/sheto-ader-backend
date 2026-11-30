package syncx

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/shetoader/backend/internal/identity"
	platformerrors "github.com/shetoader/backend/internal/platform/errors"
	"github.com/shetoader/backend/internal/platform/middleware"
)

func RegisterRoutes(router *gin.Engine, svc *Service, requireAuth gin.HandlerFunc) {
	if svc == nil {
		return
	}
	group := router.Group("/v1/sync")
	if requireAuth != nil {
		group.Use(requireAuth)
	}
	group.POST("/push", svc.pushHandler)
	group.GET("/pull", svc.pullHandler)
}

func (s *Service) pushHandler(c *gin.Context) {
	principal, ok := identity.CurrentPrincipal(c)
	if !ok {
		writeError(c, http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required")
		return
	}
	var request PushRequest
	if err := json.NewDecoder(c.Request.Body).Decode(&request); err != nil {
		writeError(c, http.StatusBadRequest, "INVALID_JSON", "Invalid request body")
		return
	}
	results, err := s.Push(c.Request.Context(), principal.BusinessID, request.Items)
	if err != nil {
		writeError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
		return
	}
	c.JSON(http.StatusOK, PushResponse{Results: results})
}

func (s *Service) pullHandler(c *gin.Context) {
	principal, ok := identity.CurrentPrincipal(c)
	if !ok {
		writeError(c, http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required")
		return
	}
	cursor := int64(0)
	if raw := c.Query("cursor"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			writeError(c, http.StatusBadRequest, "INVALID_CURSOR", "Invalid cursor")
			return
		}
		cursor = parsed
	}
	limit := 100
	if raw := c.Query("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			writeError(c, http.StatusBadRequest, "INVALID_LIMIT", "Invalid limit")
			return
		}
		limit = parsed
	}
	response, err := s.Pull(c.Request.Context(), principal.BusinessID, cursor, limit)
	if err != nil {
		writeError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
		return
	}
	c.JSON(http.StatusOK, response)
}

func writeError(c *gin.Context, status int, code string, message string) {
	platformerrors.Write(c.Writer, status, code, message, nil, middleware.GetRequestID(c))
}
