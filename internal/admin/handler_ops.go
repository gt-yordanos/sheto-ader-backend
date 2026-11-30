package admin

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type adminCreateRequest struct {
	Phone    string `json:"phone"`
	Name     string `json:"name"`
	Password string `json:"password"`
	Role     string `json:"role"`
}

type adminUpdateRequest struct {
	Name   string `json:"name"`
	Role   string `json:"role"`
	Status string `json:"status"`
}

type settingRequest struct {
	Value any `json:"value"`
}

func (h *Handler) opsSettings(c *gin.Context) {
	rows, err := h.svc.pool.Query(c.Request.Context(), `
		SELECT key, value, updated_at FROM platform_settings ORDER BY key`)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	items, err := pgx.CollectRows(rows, pgx.RowToMap)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *Handler) putOpsSetting(c *gin.Context) {
	var req settingRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Value == nil {
		writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "Invalid request", nil)
		return
	}
	ctx := c.Request.Context()
	principal, _ := CurrentAdmin(c)
	key := c.Param("key")
	_, err := h.svc.pool.Exec(ctx, `
		INSERT INTO platform_settings (key, value, updated_by, updated_at)
		VALUES ($1, $2, $3, now())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_by = EXCLUDED.updated_by, updated_at = now()`,
		key, jsonBytes(req.Value), principal.ID)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	if err := h.svc.Audit(ctx, c, principal, "ops.setting", "platform_settings", key, nil, gin.H{"value": req.Value}); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) adminList(c *gin.Context) {
	rows, err := h.svc.pool.Query(c.Request.Context(), `
		SELECT id, phone, name, role, status, totp_enabled, created_at
		FROM platform_admins ORDER BY created_at DESC`)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	items, err := pgx.CollectRows(rows, pgx.RowToMap)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *Handler) createAdminUser(c *gin.Context) {
	var req adminCreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "Invalid request", nil)
		return
	}
	admin, err := h.svc.createAdmin(c.Request.Context(), req.Phone, req.Name, req.Password, req.Role)
	if err != nil {
		writeAPIError(c, http.StatusBadRequest, "ADMIN_CREATE_FAILED", "Could not create admin", nil)
		return
	}
	principal, _ := CurrentAdmin(c)
	if err := h.svc.Audit(c.Request.Context(), c, principal, "admin.create", "platform_admins", admin.ID.String(), nil, gin.H{"role": admin.Role}); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.JSON(http.StatusCreated, admin)
}

func (h *Handler) updateAdminUser(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "Invalid request", nil)
		return
	}
	var req adminUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "Invalid request", nil)
		return
	}
	if req.Role != "" && req.Role != "super_admin" && req.Role != "finance" && req.Role != "support" {
		writeAPIError(c, http.StatusBadRequest, "INVALID_ROLE", "Invalid admin role", nil)
		return
	}
	if req.Status != "" && req.Status != "active" && req.Status != "disabled" {
		writeAPIError(c, http.StatusBadRequest, "INVALID_STATUS", "Invalid admin status", nil)
		return
	}
	principal, _ := CurrentAdmin(c)
	if principal.ID == id && req.Status == "disabled" {
		writeAPIError(c, http.StatusBadRequest, "SELF_DISABLE", "Cannot disable current admin", nil)
		return
	}
	_, err = h.svc.pool.Exec(c.Request.Context(), `
		UPDATE platform_admins SET
			name = COALESCE(NULLIF($2, ''), name),
			role = COALESCE(NULLIF($3, ''), role),
			status = COALESCE(NULLIF($4, ''), status)
		WHERE id = $1`, id, req.Name, req.Role, req.Status)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	if err := h.svc.Audit(c.Request.Context(), c, principal, "admin.update", "platform_admins", id.String(), nil, req); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) receiptLookup(c *gin.Context) {
	rows, err := h.svc.pool.Query(c.Request.Context(), `
		SELECT rc.provider, rc.ref_canonical, rc.purpose, rc.claimed_at,
			rc.business_id, b.name AS business_name, rc.purpose AS used_for
		FROM receipt_claims rc JOIN businesses b ON b.id = rc.business_id
		WHERE ($1 = '' OR rc.provider = $1) AND rc.ref_canonical = $2
		ORDER BY rc.claimed_at LIMIT 20`, c.Query("provider"), c.Query("ref"))
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	items, err := pgx.CollectRows(rows, pgx.RowToMap)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}
